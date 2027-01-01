package trialhost

import (
	"errors"

	"github.com/NickBevers/iglo-games/internal/events"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/savefile"
	"github.com/NickBevers/iglo-games/internal/trial"
	"github.com/NickBevers/iglo-games/internal/tv"
)

func (s *Supervisor) eventSave(game runner.Game, id string) error {
	g := events.Open(s.library, s.profile, id, string(game))
	if !g.Supported() {
		return savefile.ErrMissing
	}
	_, err := g.Store.Read(true)
	return err
}

func (s *Supervisor) Event(device string, q events.Request) (any, error) {
	if device == "" || device != s.device {
		return nil, runner.ErrHost
	}
	game, err := s.selectGame(q.Game)
	if errors.Is(err, tv.ErrUnsupportedConsole) || game.CoreFile() == runner.AzaharCore {
		switch q.Verb {
		case "events":
			return events.List{Events: []events.Info{}}, nil
		case "backups":
			return events.Backups{Backups: []savefile.Backup{}}, nil
		case "restore":
			return nil, savefile.ErrBackup
		default:
			return nil, events.ErrMissing
		}
	}
	if err != nil {
		return nil, err
	}
	g := events.Open(s.library, s.profile, q.Game, string(game))
	switch q.Verb {
	case "events":
		return g.List()
	case "backups":
		list, err := g.Store.Backups()
		return events.Backups{Backups: list}, err
	case "restore", "preview", "apply":
	default:
		return nil, trial.ErrRequest
	}
	var out any
	guard := savefile.Guard
	if q.Verb == "preview" {
		guard = savefile.Preview
	}
	err = s.withAdmission(guard, func() error {
		if q.Verb == "restore" {
			if !g.Supported() {
				return savefile.ErrBackup
			}
			return g.Store.Restore(q.ID)
		}
		if q.Verb == "apply" && !events.Digest.MatchString(q.Digest) || q.Verb == "preview" && q.Digest != "" {
			return trial.ErrRequest
		}
		var e error
		out, e = s.importGift(q, g.Store, g.Import)
		return e
	})
	return out, err
}

func (s *Supervisor) withAdmission(guard func(string, func() error) error, work func() error) error {
	s.mu.Lock()
	if s.failed {
		s.mu.Unlock()
		return runner.ErrHost
	}
	if s.active != nil || s.editing {
		s.mu.Unlock()
		return runner.ErrBusy
	}
	s.editing = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.editing = false; s.mu.Unlock() }()
	err := guard(s.profile, work)
	if errors.Is(err, savefile.ErrBusy) {
		err = runner.ErrBusy
	}
	if errors.Is(err, savefile.ErrLimit) {
		err = events.ErrUnavailable
	}
	return err
}

func (s *Supervisor) importGift(q events.Request, store savefile.Store, apply func(string, string) (any, error)) (any, error) {
	first := q.Verb == "apply" && !store.HasEvent()
	out, err := apply(q.ID, q.Digest)
	if err == nil && first {
		s.record(s.device, q.Game, "event")
	}
	return out, err
}
