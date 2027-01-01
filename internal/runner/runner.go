// Package runner starts one local emulator on a trusted host.
package runner

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var (
	ErrNoSession = errors.New("no_session")
	ErrMissing   = errors.New("game_missing")
	ErrCore      = errors.New("core_missing")
	ErrBusy      = errors.New("session_busy")
	ErrHost      = errors.New("host_offline")
	ErrEmulator  = errors.New("emulator_failed")
)

// Config holds trusted absolute host paths. Profile is a dedicated home
// directory. Library must be a stable read only mount throughout play.
type Config struct {
	RetroArch, Profile, Library string
	Core                        string // Single mGBA core for Run.
	Cores                       string // Trusted directory for RunGame.
	Dolphin                     string // Standalone Dolphin AppImage for RunGame.
	AutoSave                    bool   // Periodic checkpoints for RetroArch.
	CheckpointRetroArch         string // Patched binary for checkpoints and 3DS.
	Checkpoint                  string
	Save                        string
	OnSession                   func(*Session)
	Menu                        func(context.Context, *Session, context.CancelFunc)
	timing                      sessionTiming
}

// GBA is a catalog path like roms/gba/Game.gba. Only a trusted local
// caller that resolved the game ID may supply it.
type GBA string

// Valid checks the catalog path and its regular file under a stable library.
func (rom GBA) Valid(library string) bool {
	return Game(rom).emulator() == mgba && Game(rom).Valid(library)
}

func regular(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func hostPath(p string) bool {
	return filepath.IsAbs(p) && p == filepath.Clean(p) && len(p) <= 4095 && !strings.ContainsAny(p, "\x00\r\n#")
}

// Run preserves the original GBA trial with its single trusted core.
func (c Config) Run(ctx context.Context, rom GBA) error {
	if Game(rom).emulator() != mgba {
		return ErrMissing
	}
	return c.run(ctx, Game(rom), mgba, c.Core)
}

// RunGame chooses the emulator from a catalog path. Only the operator
// configures executables and the directory that holds trusted cores.
func (c Config) RunGame(ctx context.Context, rom Game) error {
	emu := rom.emulator()
	if emu == "" {
		return ErrMissing
	}
	if emu == dolphin {
		return c.run(ctx, rom, emu, "")
	}
	if !hostPath(c.Cores) {
		return ErrHost
	}
	return c.run(ctx, rom, emu, filepath.Join(c.Cores, string(emu)))
}

const gameBoyConfig = `sort_savefiles_by_content_enable = "true"
sort_savestates_by_content_enable = "true"
savestate_auto_save = "false"
savestate_auto_load = "false"
`

// Both launch modes hold one lease until the child exits. Cancellation
// requests a normal shutdown and allows ten seconds for saves.
func (c Config) run(ctx context.Context, rom Game, emu emulator, core string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !hostPath(c.Library) || !hostPath(c.Profile) || strings.Contains(c.Profile, "|") {
		return ErrHost
	}
	if emu == AzaharCore {
		if c.Save != "" {
			return ErrHost
		}
		c.AutoSave = false
		if c.CheckpointRetroArch != "" {
			c.RetroArch = c.CheckpointRetroArch
		}
	}
	if c.Save != "" && (c.Save != "event" || emu == dolphin || rom.IsFDS() || strings.ContainsAny(c.Profile, "\\\"")) {
		return ErrHost
	}
	if c.Checkpoint != "" && (!c.AutoSave || emu == dolphin) {
		return ErrNoSession
	}
	file := filepath.Join(c.Library, string(rom))
	if !hostPath(file) || !rom.Valid(c.Library) {
		return ErrMissing
	}

	lock, err := os.OpenFile(filepath.Join(c.Profile, ".iglo-games.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return ErrHost
	}
	defer lock.Close()
	if info, err := lock.Stat(); err != nil || !info.Mode().IsRegular() {
		return ErrHost
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return ErrBusy
		}
		return ErrHost
	}

	var cmd *exec.Cmd
	var session *Session
	var stop context.CancelFunc
	if emu == dolphin {
		if !hostPath(c.Dolphin) || !regular(c.Dolphin) {
			return ErrHost
		}
		// Dolphin 2609 AppImage in ES-DE b718b0a0782a, checked
		// 2026-12-21 against --help and the image launcher.
		cmd = exec.CommandContext(ctx, c.Dolphin, "--appimage-extract-and-run", "--batch", "--exec="+file)
	} else {
		// RetroArch v1.22.2 retroarch.c, checked 2026-12-21. Keep the
		// profile in charge of save directories and controller bindings.
		cfg := filepath.Join(c.Profile, ".config", "retroarch", "retroarch.cfg")
		if c.Checkpoint != "" && c.CheckpointRetroArch == "" && !regular(c.RetroArch) {
			return ErrCore
		}
		if !hostPath(c.RetroArch) || !hostPath(core) || !regular(cfg) || !regular(c.RetroArch) {
			return ErrHost
		}
		if !regular(core) {
			return ErrCore
		}
		if err := rom.CheckBIOS(c.Library); err != nil {
			return err
		}
		if c.AutoSave {
			patched := c.CheckpointRetroArch
			if patched == "" {
				patched = c.RetroArch
			}
			if hostPath(patched) && regular(patched) && c.supportsCheckpoints(ctx, patched) {
				session, err = c.newSession(rom, core)
				if err == nil {
					c.RetroArch = patched
					defer session.close()
				} else if c.Checkpoint != "" {
					return err
				} else {
					c.AutoSave = false
					log.Print("Checkpoint setup failed. Starting without checkpoints.")
				}
			} else if c.Checkpoint != "" {
				return ErrCore
			} else {
				c.AutoSave = false
				if ctx.Err() == nil {
					log.Print("RetroArch lacks Iglo checkpoint support. Starting without periodic checkpoints.")
				}
			}
		}
		args := []string{"--config", cfg, "-L", core, file}
		settings := c.retroArchOverrides(rom)
		if emu == AzaharCore {
			options, err := os.CreateTemp(c.Profile, ".iglo-azahar-*.opt")
			if err != nil {
				return ErrHost
			}
			defer os.Remove(options.Name())
			_, err = options.WriteString(azaharOptions)
			if closeErr := options.Close(); err != nil || closeErr != nil {
				return ErrHost
			}
			settings, err = c.azaharConfig(rom, options.Name())
			if err != nil {
				return err
			}
			if c.Menu != nil {
				if c.supportsCheckpoints(ctx, c.RetroArch) {
					session = &Session{jobs: make(chan func())}
					settings += pauseOverrides
				} else {
					log.Print("RetroArch lacks Iglo support. Starting without the game menu.")
				}
			}
		} else if emu == melonDS {
			dsSettings, err := c.dsConfig(rom)
			if err != nil {
				return err
			}
			settings += dsSettings
		} else if c.Save == "event" {
			dir := filepath.Join(c.Profile, c.saveTree())
			settings += "savefile_directory = \"" + dir + "\"\nsavestate_directory = \"" + dir + "\"\n"
		}
		if c.Save == "event" {
			settings += eventConfig(emu)
			if err := c.checkEventTree(rom); err != nil {
				return err
			}
		}
		if settings != "" {
			override, err := os.CreateTemp(c.Profile, ".iglo-retroarch-*.cfg")
			if err != nil {
				return ErrHost
			}
			defer os.Remove(override.Name())
			_, err = override.WriteString(settings)
			if closeErr := override.Close(); err != nil || closeErr != nil {
				return ErrHost
			}
			args = append(args, "--appendconfig", override.Name())
		}
		if session != nil {
			ctx, stop = context.WithCancel(ctx)
			defer stop()
		}
		cmd = exec.CommandContext(ctx, c.RetroArch, args...)
	}

	cmd.Dir = c.Profile
	cmd.Env = append(cmd.Environ(), "HOME="+c.Profile,
		"XDG_CONFIG_HOME="+filepath.Join(c.Profile, ".config"),
		"XDG_DATA_HOME="+filepath.Join(c.Profile, ".local", "share"),
		"XDG_CACHE_HOME="+filepath.Join(c.Profile, ".cache"))
	// Let the emulator retain the lock if this supervisor dies.
	cmd.ExtraFiles = []*os.File{lock}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	if emu == dolphin {
		// The AppImage starts a helper and the emulator. Give all three
		// processes the same shutdown request in their own process group.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	}
	cmd.WaitDelay = 10 * time.Second
	if session != nil {
		return session.run(ctx, cmd, c, stop)
	}
	return waitForEmulator(ctx, cmd)
}

func waitForEmulator(ctx context.Context, cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrHost
	}
	return waitResult(cmd.Wait())
}

func waitResult(err error) error {
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		return ErrEmulator
	}
	return nil
}
