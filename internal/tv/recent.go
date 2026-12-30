package tv

import (
	"context"
	"errors"
	"net/http"

	"github.com/NickBevers/iglo-games/internal/history"
)

type recentBroker interface {
	Recent(ctx context.Context, device string) ([]string, error)
}

type recentRemover interface {
	RemoveRecent(ctx context.Context, device, id, save string) error
}

type recentGame struct {
	game
	Save string `json:"save,omitempty"`
}

func recentError(w http.ResponseWriter, err error) {
	if errors.Is(err, errors.ErrUnsupported) {
		fail(w, 404, "unavailable")
	} else {
		fail(w, 503, "host_offline")
	}
}

func (s *Service) recentRoutes(client LaunchBroker) {
	source, _ := client.(recentBroker)
	remover, _ := client.(recentRemover)
	s.mux.HandleFunc("GET "+base+"/recent", func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength != 0 {
			fail(w, 400, "invalid_request")
			return
		}
		if source == nil {
			fail(w, 404, "unavailable")
			return
		}
		ids, err := source.Recent(r.Context(), s.device(r))
		if err != nil {
			recentError(w, err)
			return
		}
		catalog := s.catalog.Load()
		games := []recentGame{}
		seen := make(map[string]bool)
		for _, key := range ids {
			id, save, ok := history.ParseKey(key)
			if !ok || seen[key] {
				continue
			}
			seen[key] = true
			if _, err := catalog.Selection(id); err == nil {
				games = append(games, recentGame{catalog.byID[id], save})
				if len(games) == history.Limit {
					break
				}
			}
		}
		reply(w, 200, map[string]any{"games": games})
	})
	s.mux.HandleFunc("DELETE "+base+"/recent/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !history.ValidID(id) {
			fail(w, 404, "game_missing")
			return
		}
		if r.ContentLength != 0 || r.URL.ForceQuery || r.URL.RawQuery != "" && r.URL.RawQuery != "save=event" {
			fail(w, 400, "invalid_request")
			return
		}
		if remover == nil {
			fail(w, 404, "unavailable")
			return
		}
		if err := remover.RemoveRecent(r.Context(), s.device(r), id, r.URL.Query().Get("save")); err != nil {
			recentError(w, err)
			return
		}
		w.WriteHeader(204)
	})
}
