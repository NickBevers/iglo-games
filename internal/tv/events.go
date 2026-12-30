package tv

import (
	"context"
	"net/http"

	"github.com/NickBevers/iglo-games/internal/events"
	"github.com/NickBevers/iglo-games/internal/trial"
)

type eventBroker interface {
	Event(context.Context, string, events.Request) (any, error)
}

func (s *Service) eventRoutes(client LaunchBroker) {
	c, _ := client.(eventBroker)
	route := func(method, path, verb string) {
		s.mux.HandleFunc(method+" "+base+"/games/{id}/"+path, func(w http.ResponseWriter, r *http.Request) {
			q := events.Request{Verb: verb, Game: r.PathValue("id"), ID: r.PathValue("item")}
			var fields map[string]any
			if verb == "apply" {
				fields = map[string]any{"digest": &q.Digest}
			}
			if r.URL.RawQuery != "" || !body(w, r, verb != "apply", fields) || !q.Valid() {
				launchError(w, trial.ErrRequest.Error())
				return
			}
			if c == nil {
				launchError(w, "events_unavailable")
				return
			}
			out, err := c.Event(r.Context(), s.device(r), q)
			if err != nil {
				launchError(w, checkpointCode(err))
				return
			}
			if verb == "restore" {
				w.WriteHeader(204)
				return
			}
			reply(w, 200, out)
		})
	}
	route("GET", "events", "events")
	route("POST", "events/{item}/preview", "preview")
	route("POST", "events/{item}/apply", "apply")
	route("GET", "save-backups", "backups")
	route("POST", "save-backups/{item}/restore", "restore")
}
