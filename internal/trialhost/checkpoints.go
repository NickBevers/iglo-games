package trialhost

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/NickBevers/iglo-games/internal/broker"
	"github.com/NickBevers/iglo-games/internal/checkpoint"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/trial"
)

func (s *Supervisor) selection(device, id string) (runner.Game, error) {
	if device == "" || device != s.device {
		return "", runner.ErrHost
	}
	game, err := s.selectGame(id)
	if err != nil {
		return "", err
	}
	if core := game.CoreFile(); core == "" || core == runner.AzaharCore {
		return "", trial.ErrUnavailable
	}
	return game, nil
}

func (s *Supervisor) store(game runner.Game) (*checkpoint.Store, string, error) {
	return s.saveStore(game, "")
}
func (s *Supervisor) saveStore(game runner.Game, save string) (*checkpoint.Store, string, error) {
	id, err := checkpoint.SaveID(string(game), save)
	if err != nil {
		return nil, "", runner.ErrHost
	}
	store, err := checkpoint.Open(s.profile)
	return store, id, err
}

func (s *Supervisor) version(game runner.Game) (string, error) {
	path := filepath.Join(s.cores, game.CoreFile())
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", runner.ErrHost
	}
	version, err := runner.CoreVersion(path)
	if err != nil {
		return "", runner.ErrHost
	}
	return version, nil
}

func publicCheckpoint(e checkpoint.Entry, core string) broker.Checkpoint {
	if e.Kind == checkpoint.Undo {
		e.Kind = checkpoint.Auto
	}
	return broker.Checkpoint{ID: e.ID, Name: e.Name, Kind: e.Kind, Created: e.Created.UTC(), Compatible: e.Core == core}
}

func (s *Supervisor) entry(game runner.Game, id string, boot bool, save string) (broker.Checkpoint, error) {
	core, err := s.version(game)
	if err != nil {
		return broker.Checkpoint{}, err
	}
	store, key, err := s.saveStore(game, save)
	if err != nil {
		return broker.Checkpoint{}, err
	}
	defer store.Close()
	e, err := store.Get(key, id, core)
	if err != nil {
		return broker.Checkpoint{}, err
	}
	if boot {
		if err := store.CheckLoad(key, id); err != nil {
			return broker.Checkpoint{}, err
		}
	}
	return publicCheckpoint(e, core), nil
}

func (s *Supervisor) Checkpoints(device, id string) ([]broker.Checkpoint, error) {
	return s.CheckpointsFor(device, id, "")
}
func (s *Supervisor) CheckpointsFor(device, id, save string) ([]broker.Checkpoint, error) {
	game, err := s.selection(device, id)
	if err != nil {
		return nil, err
	}
	store, key, err := s.saveStore(game, save)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	entries, err := store.List(key)
	if err != nil {
		return nil, err
	}
	list := make([]broker.Checkpoint, len(entries))
	if len(entries) > 0 {
		core, err := s.version(game)
		if err != nil {
			return nil, err
		}
		for i, e := range entries {
			list[i] = publicCheckpoint(e, core)
		}
	}
	return list, nil
}

func (s *Supervisor) DeleteCheckpoint(device, gameID, id string) error {
	return s.DeleteCheckpointFor(device, gameID, id, "")
}
func (s *Supervisor) DeleteCheckpointFor(device, gameID, id, save string) error {
	game, err := s.selection(device, gameID)
	if err != nil {
		return err
	}
	if !trial.ValidCheckpoint(id) {
		return trial.ErrRequest
	}
	store, key, err := s.saveStore(game, save)
	if err != nil {
		return err
	}
	defer store.Close()
	return store.Delete(key, id)
}

func (s *Supervisor) running(device, id string) (*trial.Control, *attempt, error) {
	s.mu.Lock()
	a := s.active
	if device == "" || device != s.device || id == "" || a == nil || a.draining {
		s.mu.Unlock()
		return nil, nil, trial.ErrLaunch
	}
	s.mu.Unlock()
	select {
	case <-a.started:
	default:
		return nil, nil, trial.ErrLaunch
	}
	if a.err != nil || id != a.id {
		return nil, nil, trial.ErrLaunch
	}
	lease, ok := a.reservation.(*trial.Lease)
	if !ok || !a.autoSave {
		return nil, nil, trial.ErrUnavailable
	}
	c, err := lease.Control(device, id)
	return c, a, err
}

func (s *Supervisor) SaveCheckpoint(ctx context.Context, device, launch, name string) (broker.Checkpoint, error) {
	c, a, err := s.running(device, launch)
	if err != nil {
		return broker.Checkpoint{}, err
	}
	game, err := s.selection(device, a.game)
	if err != nil {
		return broker.Checkpoint{}, err
	}
	id, err := c.Save(ctx, name)
	if err != nil {
		return broker.Checkpoint{}, err
	}
	e, err := s.entry(game, id, false, a.save)
	if err != nil || e.Kind != checkpoint.Manual || e.Name != strings.TrimSpace(name) {
		return broker.Checkpoint{}, runner.ErrHost
	}
	return e, nil
}

func (s *Supervisor) LoadCheckpoint(ctx context.Context, device, launch, id string) error {
	c, _, err := s.running(device, launch)
	if err != nil {
		return err
	}
	return c.Load(ctx, id)
}

func (s *Supervisor) Pause(ctx context.Context, device, launch string, paused bool) (bool, error) {
	c, _, err := s.running(device, launch)
	if err != nil {
		return false, err
	}
	return c.Pause(ctx, paused)
}
