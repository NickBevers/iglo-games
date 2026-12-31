package tv

import (
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/NickBevers/iglo-games/internal/library"
)

type groupedGame struct {
	game
	Versions int    `json:"versions"`
	Version  string `json:"version"`
	Category string `json:"category"`
}
type versionGame struct {
	game
	Version string `json:"version"`
	Default bool   `json:"default"`
}

func (c *Catalog) entry(g *library.Game) groupedGame {
	v := g.Versions[0]
	file := c.byID[v.ID]
	file.Title = g.Title
	return groupedGame{file, len(g.Versions), v.Label, g.Category}
}

func validFilter(c *Catalog, r *http.Request, q url.Values) bool {
	if r.ContentLength != 0 || q.Has("category") && q.Get("category") == "" {
		return false
	}
	for _, values := range q {
		if len(values) != 1 {
			return false
		}
	}
	return c.library.Valid(q.Get("system"), q.Get("category"))
}

func (s *Service) grouped(w http.ResponseWriter, r *http.Request, params url.Values) {
	c := s.catalog.Load()
	q := strings.ToLower(strings.TrimSpace(params.Get("q")))
	if params.Get("grouped") != "1" || !validFilter(c, r, params) || !utf8.ValidString(params.Get("q")) || strings.IndexFunc(q, unicode.IsControl) >= 0 {
		fail(w, 400, "invalid_request")
		return
	}
	system, category, cursor := params.Get("system"), params.Get("category"), params.Get("cursor")
	prefix := strings.Join([]string{"grouped", c.library.Digest, system, category, q, ""}, "\x00")
	games := []groupedGame{}
	next := ""
	for _, g := range c.library.Games {
		if !g.Matches(system, category, q) {
			continue
		}
		if cursor != "" {
			if opaque(prefix+g.Versions[0].ID) == cursor {
				cursor = ""
			}
			continue
		}
		if len(games) == pageSize {
			next = opaque(prefix + games[len(games)-1].ID)
			break
		}
		games = append(games, c.entry(g))
	}
	if cursor != "" {
		fail(w, 400, "invalid_cursor")
		return
	}
	reply(w, 200, map[string]any{"grouped": true, "games": games, "next_cursor": next})
}

func (s *Service) libraryRoutes() {
	route := func(path string, handle func(http.ResponseWriter, *Catalog, string)) {
		s.mux.HandleFunc("GET "+base+path, func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength != 0 || r.URL.RawQuery != "" {
				fail(w, 400, "invalid_request")
				return
			}
			handle(w, s.catalog.Load(), r.PathValue("id"))
		})
	}
	route("/systems/{id}/categories", func(w http.ResponseWriter, c *Catalog, id string) {
		cats := c.library.Categories[id]
		if cats == nil {
			fail(w, 404, "system_missing")
			return
		}
		reply(w, 200, map[string]any{"categories": cats})
	})
	route("/games/{id}/versions", func(w http.ResponseWriter, c *Catalog, id string) {
		g := c.library.ByFile[id]
		if g == nil {
			fail(w, 404, "game_missing")
			return
		}
		versions := []versionGame{}
		for i, v := range g.Versions[:min(100, len(g.Versions))] {
			versions = append(versions, versionGame{c.byID[v.ID], v.Label, i == 0})
		}
		reply(w, 200, map[string]any{"versions": versions})
	})
	s.mux.HandleFunc("GET "+base+"/random", s.random)
}

func (s *Service) random(w http.ResponseWriter, r *http.Request) {
	c := s.catalog.Load()
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || !validFilter(c, r, params) {
		fail(w, 400, "invalid_request")
		return
	}
	for key := range params {
		if key != "system" && key != "category" {
			fail(w, 400, "invalid_request")
			return
		}
	}
	system, category := params.Get("system"), params.Get("category")
	var choices []*library.Game
	for _, g := range c.library.Games {
		if g.Matches(system, category, "") {
			choices = append(choices, g)
		}
	}
	if len(choices) == 0 {
		fail(w, 404, "game_missing")
		return
	}
	reply(w, 200, map[string]any{"game": c.entry(choices[s.pick(len(choices))])})
}
