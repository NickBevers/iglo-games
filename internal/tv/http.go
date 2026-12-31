package tv

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/NickBevers/iglo-games/internal/trial"
)

const base = "/api/gaming/tv/v1"

type backend interface {
	prepare(context.Context, string, request) (launch, string)
	cancel(context.Context, string, string) error
}
type Service struct {
	catalog  atomic.Pointer[Catalog]
	devices  map[[32]byte]string
	host     backend
	versions versionBroker
	mux      *http.ServeMux
	pick     func(int) int
}

// New accepts a dedicated random bearer for each TV. No Wolf adapter is
// enabled until session attribution and save ownership are verified.
func New(c *Catalog, tokens map[string]string) (*Service, error) {
	s := &Service{devices: map[[32]byte]string{}, mux: http.NewServeMux()}
	if len(tokens) == 0 {
		return nil, errors.New("no TVs configured")
	}
	for device, token := range tokens {
		key := sha256.Sum256([]byte("Bearer " + token))
		if device == "" || len(token) < 32 || strings.ContainsAny(token, " \r\n\t") || s.devices[key] != "" {
			return nil, errors.New("invalid TV credentials")
		}
		s.devices[key] = device
	}
	s.Replace(c)
	s.pick = rand.IntN
	s.libraryRoutes()
	s.mux.HandleFunc("GET "+base+"/systems", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]any{"systems": s.catalog.Load().systems})
	})
	s.mux.HandleFunc("GET "+base+"/games", s.games)
	s.mux.HandleFunc("GET "+base+"/games/{id}/cover", s.cover)
	s.mux.HandleFunc("POST "+base+"/launches", s.prepare)
	s.mux.HandleFunc("DELETE "+base+"/launches/{id}", func(w http.ResponseWriter, r *http.Request) {
		if s.host != nil && s.host.cancel(r.Context(), s.device(r), r.PathValue("id")) != nil {
			fail(w, 503, "host_offline")
			return
		}
		w.WriteHeader(204)
	})
	return s, nil
}
func (s *Service) Replace(c *Catalog) { s.catalog.Store(c) }
func (s *Service) device(r *http.Request) string {
	return s.devices[sha256.Sum256([]byte(r.Header.Get("Authorization")))]
}
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if len(r.Header.Values("Authorization")) != 1 || s.device(r) == "" {
		fail(w, 401, "unauthorized")
		return
	}
	s.mux.ServeHTTP(w, r)
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, code string) {
	reply(w, status, map[string]string{"error": code})
}
func (s *Service) games(w http.ResponseWriter, r *http.Request) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q.Get("q")) > 512 || len(q.Get("system")) > 16 || len(q.Get("cursor")) > 64 {
		fail(w, 400, "invalid_request")
		return
	}
	if q.Has("grouped") || q.Has("category") {
		s.grouped(w, r, q)
		return
	}
	p, ok := s.catalog.Load().search(q.Get("system"), q.Get("q"), q.Get("cursor"))
	if !ok {
		fail(w, 400, "invalid_cursor")
		return
	}
	reply(w, 200, p)
}
func (s *Service) cover(w http.ResponseWriter, r *http.Request) {
	c := s.catalog.Load()
	name := c.byID[r.PathValue("id")].cover
	if name == "" {
		fail(w, 404, "cover_missing")
		return
	}
	data, mime := c.coverData(r.Context(), name)
	if data == nil {
		fail(w, 404, "cover_missing")
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Write(data)
}

var requestID = regexp.MustCompile("^[a-zA-Z0-9._~-]{1,128}$")

func (s *Service) prepare(w http.ResponseWriter, r *http.Request) {
	var req request
	fields := map[string]any{"save": &req.Save, "game_id": &req.Game, "request_id": &req.ID, "auto_save": &req.AutoSave, "checkpoint_id": &req.Checkpoint}
	if !body(w, r, false, fields) || fields["save"] == nil && req.Save != "event" || req.Game == "" || !requestID.MatchString(req.ID) || fields["checkpoint_id"] == nil && (!req.AutoSave || !trial.ValidCheckpoint(req.Checkpoint)) {
		fail(w, 400, "invalid_request")
		return
	}
	if req.Checkpoint != "" || req.Save != "" {
		h, ok := s.host.(*trialBackend)
		if !ok || h.broker == nil {
			if req.Save != "" {
				fail(w, 422, "events_unavailable")
				return
			}
			fail(w, 422, "checkpoints_unavailable")
			return
		}
	}
	var out launch
	var code string
	if _, model := s.host.(*launches); model || s.host == nil {
		_, code = s.catalog.Load().gba(req.Game)
	}
	if code == "" {
		if s.host == nil {
			code = "host_offline"
		} else {
			out, code = s.host.prepare(r.Context(), s.device(r), req)
		}
	}
	if code != "" {
		launchError(w, code)
		return
	}
	reply(w, 200, out)
}
