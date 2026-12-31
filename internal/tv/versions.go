package tv

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/NickBevers/iglo-games/internal/broker"
	"github.com/NickBevers/iglo-games/internal/history"
)

type versionBroker interface {
	Versions(context.Context, string, []string) (broker.Versions, error)
	Choose(context.Context, string, []string, bool) error
}

type versionGame struct {
	game
	Version    string    `json:"version"`
	Default    bool      `json:"default"`
	Chosen     bool      `json:"chosen,omitempty"`
	Save       time.Time `json:"save_at,omitzero"`
	Event      time.Time `json:"event_save_at,omitzero"`
	Checkpoint time.Time `json:"checkpoint_at,omitzero"`
}

func (s *Service) version(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength != 0 || r.URL.RawQuery != "" || r.URL.ForceQuery && (r.Method == "PUT" || r.Method == "DELETE") {
		fail(w, 400, "invalid_request")
		return
	}
	id := r.PathValue("id")
	c := s.catalog.Load()
	g := c.library.ByFile[id]
	if g == nil {
		fail(w, 404, "game_missing")
		return
	}
	ids := make([]string, min(history.VersionLimit, len(g.Versions)))
	for i := range ids {
		ids[i] = g.Versions[i].ID
	}
	if r.Method == "PUT" || r.Method == "DELETE" {
		if r.Method == "PUT" {
			i := slices.Index(ids, id)
			if i < 0 {
				fail(w, 400, "invalid_request")
				return
			}
			ids[0], ids[i] = ids[i], ids[0]
		}
		if s.versions == nil {
			fail(w, 404, "unavailable")
			return
		}
		if err := s.versions.Choose(r.Context(), s.device(r), ids, r.Method == "DELETE"); err != nil {
			recentError(w, err)
			return
		}
		w.WriteHeader(204)
		return
	}
	var status broker.Versions
	if s.versions != nil {
		if v, err := s.versions.Versions(r.Context(), s.device(r), ids); err == nil {
			status = v
		}
	}
	saves, start := "unknown", ids[0]
	var latest, auto time.Time
	versions := make([]versionGame, len(ids))
	for i, file := range ids {
		v := versionGame{game: c.byID[file], Version: g.Versions[i].Label, Default: i == 0, Chosen: file == status.Chosen}
		if len(status.Times) == len(g.Versions) {
			saves = "known"
			t := status.Times[i]
			v.Save, v.Event, v.Checkpoint = t.Save, t.Event, t.Checkpoint
			if latest.IsZero() && t.Auto.After(auto) {
				auto, start = t.Auto, file
			}
			for _, at := range []time.Time{v.Save, v.Event, t.Manual} {
				if at.After(latest) {
					latest, start = at, file
				}
			}
		}
		versions[i] = v
	}
	if slices.Contains(ids, status.Chosen) {
		start = status.Chosen
	}
	reply(w, 200, map[string]any{"versions": versions, "saves": saves, "start": start})
}
