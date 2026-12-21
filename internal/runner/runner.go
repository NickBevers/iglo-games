// Package runner starts one local emulator on a trusted host.
package runner

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrMissing  = errors.New("game_missing")
	ErrCore     = errors.New("core_missing")
	ErrBusy     = errors.New("session_busy")
	ErrHost     = errors.New("host_offline")
	ErrEmulator = errors.New("emulator_failed")
)

// Config holds trusted absolute host paths. Profile is a dedicated home
// directory. Library must be a stable read only mount throughout play.
type Config struct {
	RetroArch, Core, Profile, Library string
}

// GBA is a catalog path like roms/gba/Game.gba. Only a trusted local
// caller that resolved the game ID may supply it.
type GBA string

// Valid checks the catalog path and its regular file under a stable library.
func (rom GBA) Valid(library string) bool {
	const prefix = "roms/gba/"
	name, ok := strings.CutPrefix(string(rom), prefix)
	if !ok || len(name) > 255 || strings.HasPrefix(name, ".") ||
		!utf8.ValidString(name) || strings.ContainsAny(name, "/\\#") ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 ||
		!strings.EqualFold(filepath.Ext(name), ".gba") {
		return false
	}
	root, err := os.OpenRoot(library)
	if err != nil {
		return false
	}
	defer root.Close()
	for _, dir := range []string{"roms", "roms/gba"} {
		if info, err := root.Lstat(dir); err != nil || !info.IsDir() {
			return false
		}
	}
	info, err := root.Lstat(string(rom))
	return err == nil && info.Mode().IsRegular()
}

func regular(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// Run holds the profile until the child exits. Cancellation requests a
// normal shutdown and allows ten seconds for saves before forcing exit.
func (c Config) Run(ctx context.Context, rom GBA) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, p := range []string{c.RetroArch, c.Core, c.Profile, c.Library} {
		if !filepath.IsAbs(p) || p != filepath.Clean(p) || len(p) > 4095 || strings.ContainsAny(p, "\x00\r\n#") {
			return ErrHost
		}
	}
	if !regular(c.Core) {
		return ErrCore
	}
	cfg := filepath.Join(c.Profile, ".config", "retroarch", "retroarch.cfg")
	if !regular(cfg) || !regular(c.RetroArch) {
		return ErrHost
	}
	if !rom.Valid(c.Library) {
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

	// RetroArch v1.22.2 retroarch.c, checked 2026-12-21. Keep the profile
	// config in charge of save directories and controller bindings.
	cmd := exec.CommandContext(ctx, c.RetroArch, "--config", cfg, "-L", c.Core, filepath.Join(c.Library, string(rom)))
	cmd.Dir = c.Profile
	cmd.Env = append(cmd.Environ(), "HOME="+c.Profile, "XDG_CONFIG_HOME="+filepath.Join(c.Profile, ".config"))
	// Let the emulator retain the lock if this supervisor dies.
	cmd.ExtraFiles = []*os.File{lock}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 10 * time.Second
	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrHost
	}
	if err := cmd.Wait(); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		return ErrEmulator
	}
	return nil
}
