package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
)

const checkpointOverrides = pauseOverrides + `config_save_on_exit = "false"
savestate_auto_save = "false"
savestate_auto_load = "false"
`

const pauseOverrides = `stdin_cmd_enable = "true"
network_cmd_enable = "false"
pause_nonactive = "false"
input_pause_toggle = "nul"
input_pause_toggle_btn = "nul"
input_pause_toggle_axis = "nul"
input_pause_toggle_mbtn = "nul"
`

// The direct host's RetroArch v1.22.2 only saves to the current manual slot
// with SAVE_STATE. The pinned Iglo patch adds this separate checkpoint
// command, which writes outside the manual slot namespace.
const checkpointCommand = "IGLO_CHECKPOINT_SAVE 1\n"

func (c Config) supportsCheckpoints(ctx context.Context, binary string) bool {
	probe, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probe, binary, "--features")
	cmd.Dir = c.Profile
	// A child of the binary can hold the pipe open after the timeout.
	cmd.WaitDelay = time.Second
	output, err := cmd.Output()
	return err == nil && bytes.Contains(output, []byte("\nIglo checkpoint stdin v1\n"))
}

func (c Config) retroArchOverrides(rom Game) string {
	var settings string
	if rom.emulator().sortByConsole() {
		// Different systems can use the same content basename.
		settings = gameBoyConfig
	}
	if rom.IsFDS() {
		settings += fdsConfig(c.Library)
	}
	if c.AutoSave {
		settings += checkpointOverrides
	}
	return settings
}

type sessionTiming struct {
	interval, publish, ready, frames time.Duration
}

// Session serializes requests for one running RetroArch process.
type Session struct {
	life   context.Context
	jobs   chan func()
	stdin  *os.File
	output replies
	timing sessionTiming

	disk                         *checkpoint.DiskImage
	store                        *checkpoint.Store
	root                         *os.Root
	game, core, stem, slot, tree string
	pausedSinceLoad              bool
	tvPaused, menuPaused         bool
	loaded, firstBattery         bool
	stateSize                    int64
	logged                       map[string]bool
}

func (c Config) newSession(rom Game, core string) (*Session, error) {
	version, err := CoreVersion(core)
	if err != nil {
		return nil, ErrCore
	}
	game, err := checkpoint.SaveID(string(rom), c.Save)
	if err != nil {
		return nil, err
	}
	store, err := checkpoint.Open(c.Profile)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(c.Profile)
	if err != nil {
		store.Close()
		return nil, err
	}
	name := filepath.Base(string(rom))
	s := &Session{disk: rom.DiskImage(c.Library), tree: c.saveTree(), store: store, root: root, game: game, core: version, stem: strings.TrimSuffix(name, filepath.Ext(name)),
		jobs: make(chan func()), logged: make(map[string]bool), timing: c.timing}
	switch rom.emulator() {
	case Snes9xCore, FCEUmmCore:
		s.tree = filepath.Dir(rom.SavePath(c.Save))
	}
	if s.timing.interval == 0 {
		s.timing = sessionTiming{time.Minute, 5 * time.Second, 20 * time.Second, time.Second}
	}
	if c.Checkpoint != "" {
		_, err = store.Get(game, c.Checkpoint, version)
	}
	if err == nil {
		s.stateSize, err = store.LastSize(game)
	}
	if err == nil && c.Checkpoint != "" {
		err = store.CheckSpace(s.stateSize)
	}
	if err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

func (s *Session) close() {
	s.root.Close()
	s.store.Close()
}

func (s *Session) run(ctx context.Context, cmd *exec.Cmd, c Config, stop context.CancelFunc) error {
	reader, writer, err := os.Pipe()
	if err != nil {
		return ErrHost
	}
	defer reader.Close()
	defer writer.Close()
	s.stdin = writer
	s.life = ctx
	s.output.ch = make(chan string, 1)
	cmd.Stdin, cmd.Stdout = reader, &s.output
	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrHost
	}
	reader.Close()
	exited := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		stop()
		exited <- waitResult(err)
	}()
	// Let the callback use the session immediately, even during startup.
	finished := make(chan error, 1)
	go func() {
		if c.Checkpoint != "" {
			if err := s.boot(c.Checkpoint); err != nil {
				stop()
				finished <- err
				return
			}
		}
		if c.Menu != nil {
			go s.runMenu(context.WithValue(ctx, menuKey{}, true), c, stop)
		}
		s.serve()
		finished <- nil
	}()
	if s.HasCheckpoints() && c.OnSession != nil {
		c.OnSession(s)
	}
	bootErr := <-finished
	err = <-exited
	if s.HasCheckpoints() && s.loaded {
		s.removeReserved()
	}
	if bootErr != nil {
		return bootErr
	}
	return err
}

// Only this loop and the boot sequence may send commands. A second save
// during content_save_iglo_checkpoint in tasks/task_save.c is dropped.
func (s *Session) serve() {
	var ticks <-chan time.Time
	if s.HasCheckpoints() {
		ticker := time.NewTicker(s.timing.interval)
		defer ticker.Stop()
		ticks = ticker.C
	}
	for s.life.Err() == nil {
		select {
		case <-s.life.Done():
			return
		case job := <-s.jobs:
			job()
		case <-ticks:
			if err := s.tick(); err != nil && s.life.Err() == nil {
				s.logOnce(err)
			}
		}
	}
}

func (s *Session) logOnce(err error) {
	kind := "io"
	for _, known := range []error{checkpoint.ErrInvalid, checkpoint.ErrSpace, checkpoint.ErrLimit, checkpoint.ErrMissing, checkpoint.ErrName, checkpoint.ErrCore, context.DeadlineExceeded, os.ErrPermission} {
		if errors.Is(err, known) {
			kind = known.Error()
			break
		}
	}
	if !s.logged[kind] {
		s.logged[kind] = true
		log.Printf("RetroArch checkpoint failed (%s).", kind)
	}
}

func (s *Session) tick() error {
	if !s.HasCheckpoints() {
		return ErrNoSession
	}
	ctx, cancel := context.WithTimeout(s.life, 8*time.Second)
	defer cancel()
	status, err := s.status(ctx)
	if err != nil || status != playing {
		return err
	}
	_, err = s.save(ctx, checkpoint.Auto, "")
	return err
}

func (s *Session) save(ctx context.Context, kind checkpoint.Kind, name string) (checkpoint.Entry, error) {
	if err := s.publish(ctx); err != nil {
		return checkpoint.Entry{}, err
	}
	return s.store.Add(s.game, s.slot+suffix, kind, name, s.core, time.Now())
}

func (s *Session) runMenu(menu context.Context, c Config, stop context.CancelFunc) {
	defer func() {
		if v := recover(); v != nil {
			log.Printf("Game menu disabled. %q", fmt.Sprint(v))
			for menu.Err() == nil {
				if _, err := s.SetPaused(menu, false); err == nil {
					return
				}
				if delay(menu, time.Second) != nil {
					return
				}
			}
		}
	}()
	c.Menu(menu, s, stop)
}
