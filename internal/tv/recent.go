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

func (s *Service) recent(source recentBroker) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ids, err := source.Recent(r.Context(), s.device(r))
		if errors.Is(err, errors.ErrUnsupported) {
			fail(w, 404, "unavailable")
			return
		}
		if err != nil {
			fail(w, 503, "host_offline")
			return
		}
		catalog := s.catalog.Load()
		games := []game{}
		seen := make(map[string]bool)
		for _, id := range ids {
			if seen[id] {
				continue
			}
			seen[id] = true
			if _, err := catalog.Selection(id); err == nil {
				games = append(games, catalog.byID[id])
				if len(games) == history.Limit {
					break
				}
			}
		}
		reply(w, 200, map[string]any{"games": games})
	}
}
