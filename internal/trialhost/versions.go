package trialhost

import (
	"errors"
	"path"
	"time"

	"github.com/NickBevers/iglo-games/internal/broker"
	"github.com/NickBevers/iglo-games/internal/checkpoint"
	"github.com/NickBevers/iglo-games/internal/history"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/tv"
)

func (s *Supervisor) Choose(device string, ids []string, forget bool) error {
	if device == "" || device != s.device || !history.ValidGroup(ids) {
		return runner.ErrHost
	}
	if !forget {
		if _, err := s.selectGame(ids[0]); err != nil {
			return err
		}
	}
	if s.historyDir == "" {
		return errors.ErrUnsupported
	}
	return history.Choose(s.historyDir, device, ids, forget)
}

func (s *Supervisor) Choice(device string, ids []string) (broker.Versions, error) {
	if device == "" || device != s.device || !history.ValidGroup(ids) {
		return broker.Versions{}, runner.ErrHost
	}
	return broker.Versions{Chosen: history.Choice(s.historyDir, device, ids)}, nil
}

func (s *Supervisor) Versions(device string, ids []string) (broker.Versions, error) {
	deadline := time.Now().Add(1500 * time.Millisecond)
	v, err := s.Choice(device, ids)
	if err != nil {
		return v, err
	}
	store, err := checkpoint.Open(s.profile)
	if err != nil {
		return v, nil
	}
	defer store.Close()
	times := make([]broker.SaveTimes, len(ids))
	var system string
	for i, file := range ids {
		if !time.Now().Before(deadline) {
			return v, nil
		}
		g, err := s.selectGame(file)
		if errors.Is(err, tv.ErrUnsupportedConsole) {
			continue
		}
		if err != nil {
			return v, nil
		}
		if system != "" && path.Dir(string(g)) != system {
			return v, nil
		}
		system = path.Dir(string(g))
		if g.CoreFile() == runner.AzaharCore {
			return v, nil
		}
		disk := g.DiskImage(s.library)
		for _, variant := range []string{"", "event"} {
			if disk != nil && variant == "event" {
				continue
			}
			id, err := checkpoint.SaveID(string(g), variant)
			if err != nil {
				return v, nil
			}
			t, err := store.Times(id, g.SavePath(variant), s.profileUID, system == "roms/n64", disk)
			if err != nil {
				return v, nil
			}
			if variant == "" {
				times[i].Save = t.Save
			} else {
				times[i].Event = t.Save
			}
			keepLatest(&times[i].Checkpoint, t.Latest)
			keepLatest(&times[i].Manual, t.Manual)
			keepLatest(&times[i].Auto, t.Auto)
		}
	}
	if time.Now().Before(deadline) {
		v.Times = times
	}
	return v, nil
}

func keepLatest(dst *time.Time, at time.Time) {
	if at.After(*dst) {
		*dst = at
	}
}
