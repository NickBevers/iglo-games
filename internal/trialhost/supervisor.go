// Package trialhost owns a serial supervisor for one paired TV.
// The catalog can request a game by ID. It cannot supply any host paths.
package trialhost

import (
	"context"
	"log"
	"path/filepath"
	"sync"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/savefile"
	"github.com/NickBevers/iglo-games/internal/trial"
)

type reservation interface {
	Prepare(string, string, runner.Game) (string, error)
	Ready(context.Context, string) bool
	Cancel(string, string)
	Close()
}

type generation struct {
	reservation
	supervise func(context.Context) error
}

type attempt struct {
	request, game, id, checkpoint, save string
	autoSave                            bool
	generation
	started  chan struct{}
	finished chan struct{}
	draining bool
	err      error
}

type Supervisor struct {
	ctx        context.Context
	device     string
	selectGame func(string) (runner.Game, error)
	provision  func(context.Context, runner.Game, bool) (generation, error)

	mu                      sync.Mutex
	active                  *attempt
	failed                  bool
	historyDir              string
	profileUID, coreUID     uint32
	profile, cores, library string
	editing                 bool
	ledger                  string
	used                    map[string]bool
	workers                 sync.WaitGroup
}

// Prepare serializes launches without holding the mutex while calling Docker.
// A retry waits for the same result. Never replay a completed request.
func (s *Supervisor) Prepare(ctx context.Context, device, requestID, gameID string, autoSave bool, checkpointID ...string) (string, error) {
	if ctx.Err() != nil || s.ctx.Err() != nil || device != s.device || requestID == "" || gameID == "" {
		return "", runner.ErrHost
	}
	game, err := s.selectGame(gameID)
	if err != nil {
		return "", err
	}
	boot, save, err := trial.LaunchOptions(autoSave, checkpointID)
	if err != nil {
		return "", err
	}
	if game.CoreFile() == runner.AzaharCore {
		if boot != "" {
			return "", trial.ErrUnavailable
		}
		if save != "" {
			return "", savefile.ErrMissing
		}
		autoSave = false
	}
	if save != "" && game.IsFDS() {
		return "", savefile.ErrMissing
	}
	if core := game.OptionalCore(); core != "" && !trustedBy(filepath.Join(s.cores, core), false, false, s.coreUID) {
		return "", runner.ErrCore
	}
	if err := game.CheckBIOS(s.library); err != nil {
		return "", err
	}
	if game.IsFDS() && !canMountFDS(filepath.Dir(s.cores), s.library) {
		return "", runner.ErrBIOS
	}
	if autoSave && game.CoreFile() == "" {
		return "", trial.ErrUnavailable
	}
	s.mu.Lock()
	if s.failed || ctx.Err() != nil || s.ctx.Err() != nil {
		s.mu.Unlock()
		return "", runner.ErrHost
	}
	a := s.active
	// Immediate relaunch after Home waits for verified retirement only.
	if a != nil && a.draining && a.request != requestID {
		s.mu.Unlock()
		timer := time.NewTimer(8 * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return "", runner.ErrHost
		case <-s.ctx.Done():
			return "", runner.ErrHost
		case <-timer.C:
			return "", runner.ErrBusy
		case <-a.finished:
		}
		s.mu.Lock()
		if s.failed || ctx.Err() != nil || s.ctx.Err() != nil {
			s.mu.Unlock()
			return "", runner.ErrHost
		}
		a = s.active
	}
	// Only a new launch needs the state. Keep disk reads outside the lock.
	if s.editing {
		s.mu.Unlock()
		return "", runner.ErrBusy
	}
	if a == nil && (boot != "" || save != "") {
		s.mu.Unlock()
		if save != "" {
			if err := s.eventSave(game, gameID); err != nil {
				return "", err
			}
		}
		if boot != "" {
			if _, err := s.entry(game, boot, true, save); err != nil {
				return "", err
			}
		}
		s.mu.Lock()
		if s.failed || ctx.Err() != nil || s.ctx.Err() != nil {
			s.mu.Unlock()
			return "", runner.ErrHost
		}
		a = s.active
	}
	if s.editing {
		s.mu.Unlock()
		return "", runner.ErrBusy
	}
	if a == nil {
		if s.ledger != "" {
			if err := remember(s.ledger, device, requestID); err != nil {
				s.mu.Unlock()
				return "", err
			}
			if ctx.Err() != nil || s.ctx.Err() != nil {
				s.mu.Unlock()
				return "", runner.ErrHost
			}
		} else {
			// Disposable hosts have no persistent request directory.
			if s.used[requestID] || len(s.used) >= 1024 {
				s.mu.Unlock()
				return "", runner.ErrBusy
			}
			s.used[requestID] = true
		}
		a = &attempt{request: requestID, game: gameID, autoSave: autoSave, checkpoint: boot, save: save, started: make(chan struct{}), finished: make(chan struct{})}
		s.active = a

		s.workers.Go(func() { s.run(a, game) })
	} else if a.request != requestID || a.game != gameID || a.autoSave != autoSave || a.checkpoint != boot || a.save != save {
		s.mu.Unlock()
		return "", runner.ErrBusy
	}
	s.mu.Unlock()
	select {
	case <-ctx.Done():
		return "", runner.ErrHost
	case <-a.started:
	}
	if a.err != nil {
		return "", a.err
	}
	if a.id == "" || !a.Ready(ctx, a.id) || ctx.Err() != nil {
		return "", runner.ErrHost
	}
	return a.id, nil
}

// The HTTP request ends before the game starts. Only the supervisor owns
// the lifetime of the generation and its independent launch deadline.
func (s *Supervisor) run(a *attempt, game runner.Game) {
	g, err := s.provision(s.ctx, game, a.autoSave)
	if err == nil {
		a.generation = g
		if l, ok := g.reservation.(*trial.Lease); ok {
			l.Checkpoint = a.checkpoint
			l.Save = a.save
			if s.historyDir != "" {
				l.HandedOff = func() { s.record(s.device, a.game, a.save) }
			}
		}
		a.id, err = g.Prepare(s.device, a.request, game)
	}
	a.err = err
	close(a.started)
	if err == nil {
		err = g.supervise(s.ctx)
	}
	if g.reservation != nil {
		g.Close()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed = err != nil && !(a.err == runner.ErrBusy && g.reservation == nil)
	s.active = nil
	close(a.finished)
}

func (s *Supervisor) Cancel(device, id string) {
	s.mu.Lock()
	a := s.active
	s.mu.Unlock()
	if a == nil || device != s.device || id == "" {
		return
	}
	select {
	case <-a.started:
		if a.id == id {
			s.mu.Lock()
			if s.active == a && !a.draining {
				log.Print("Game session release requested by paired client.")
				a.draining = true
			}
			s.mu.Unlock()
			a.Cancel(device, id)
		}
	default:
	}
}

// Wait is called after the listener and all its handlers have stopped.
func (s *Supervisor) Wait() error {
	s.workers.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed {
		return runner.ErrHost
	}
	return nil
}

// Keep the test boundary small. Real deployments always use a managed lease.
var _ reservation = (*trial.Lease)(nil)
