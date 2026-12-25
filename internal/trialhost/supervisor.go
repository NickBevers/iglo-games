// Package trialhost owns a serial supervisor for one shared profile.
// The catalog can request a game by ID. It cannot supply any host paths.
package trialhost

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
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
	device, request, game, id string
	autoSave                  bool
	generation
	started  chan struct{}
	finished chan struct{}
	draining bool
	err      error
}

type provisioner func(context.Context, runner.Game, bool) (generation, error)

type Supervisor struct {
	ctx        context.Context
	device     string
	members    map[string]provisioner
	selectGame func(string) (runner.Game, error)
	provision  provisioner

	mu         sync.Mutex
	active     *attempt
	failed     bool
	historyDir string
	ledger     string
	used       map[string]bool
	workers    sync.WaitGroup
}

func (s *Supervisor) member(device string) bool {
	return device != "" && (device == s.device || s.members[device] != nil)
}

// Prepare serializes launches without holding the mutex while calling Docker.
// A retry waits for the same result. Never replay a completed request.
func (s *Supervisor) Prepare(ctx context.Context, device, requestID, gameID string, autoSave bool) (string, error) {
	if ctx.Err() != nil || s.ctx.Err() != nil || !s.member(device) || requestID == "" || gameID == "" {
		return "", runner.ErrHost
	}
	game, err := s.selectGame(gameID)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	if s.failed || ctx.Err() != nil || s.ctx.Err() != nil {
		s.mu.Unlock()
		return "", runner.ErrHost
	}
	a := s.active
	// Immediate relaunch after Home waits for verified retirement only.
	if a != nil && a.device == device && a.draining && a.request != requestID {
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
			key := device + "\x00" + requestID
			if s.used[key] || len(s.used) >= 1024 {
				s.mu.Unlock()
				return "", runner.ErrBusy
			}
			s.used[key] = true
		}
		a = &attempt{device: device, request: requestID, game: gameID, autoSave: autoSave, started: make(chan struct{}), finished: make(chan struct{})}
		s.active = a

		s.workers.Go(func() { s.run(a, game) })
	} else if a.device != device || a.request != requestID || a.game != gameID || a.autoSave != autoSave {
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
	provision := s.provision
	if a.device != s.device {
		provision = s.members[a.device]
	}
	g, err := provision(s.ctx, game, a.autoSave)
	if err == nil {
		a.generation = g
		if l, ok := g.reservation.(*trial.Lease); ok && s.historyDir != "" {
			l.HandedOff = func() { s.record(a.device, a.game) }
		}
		a.id, err = g.Prepare(a.device, a.request, game)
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
	s.failed = err != nil
	s.active = nil
	close(a.finished)
}

func (s *Supervisor) Cancel(device, id string) {
	s.mu.Lock()
	a := s.active
	s.mu.Unlock()
	if a == nil || device != a.device || id == "" {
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
