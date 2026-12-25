package tv

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var tv1 = strings.Repeat("a", 32)
var tv2 = strings.Repeat("b", 32)

func fixture(t *testing.T) (*Service, *Catalog, string) {
	t.Helper()
	dir := t.TempDir()
	for _, p := range []string{"roms/gba/Pokémon (USA).gba", "roms/gb/Pokémon.gb", "roms/gba/gamelist.xml", "roms/gba/.hidden", "covers/gba/Pokémon (USA).PNG"} {
		name := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		data := []byte("fixture")
		if strings.HasPrefix(p, "covers/") {
			data = fixturePNG(t, 2, 1)
		}
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "roms/gba/link.gba")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	c, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(c, map[string]string{"one": tv1, "two": tv2})
	if err != nil {
		t.Fatal(err)
	}
	return s, c, dir
}
func call(s *Service, method, url, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, base+url, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}
func TestCatalog(t *testing.T) {
	s, c, dir := fixture(t)
	for _, url := range []string{"/games", "/systems", "/games/abc/cover", "/launches"} {
		if w := call(s, "GET", url, "wrong", ""); w.Code != 401 {
			t.Fatal(w.Code)
		}
	}
	w := call(s, "GET", "/systems", tv1, "")
	if strings.TrimSpace(w.Body.String()) != `{"systems":[{"id":"gb","label":"Game Boy","count":1},{"id":"gba","label":"Game Boy Advance","count":1}]}` {
		t.Fatal(w.Body)
	}
	w = call(s, "GET", "/games?q=POK%C3%89", tv2, "")
	var p page
	if json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Games) != 2 || strings.Contains(w.Body.String(), "USA") {
		t.Fatal(w.Body)
	}
	id := p.Games[1].ID
	if !p.Games[1].HasCover || p.Games[1].Title != "Pokémon" {
		t.Fatal(p)
	}
	url := "/games/" + id + "/cover"
	if w = call(s, "GET", url, tv1, ""); w.Body.String() != string(fixturePNG(t, 2, 1)) || w.Header().Get("Content-Type") != "image/png" {
		t.Fatal(w.Body)
	}
	name := filepath.Join(dir, c.byID[id].cover)
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", name); err != nil {
		t.Fatal(err)
	}
	if w = call(s, "GET", url, tv1, ""); w.Code != 404 {
		t.Fatal(w.Code)
	}
	for i := range pageSize {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("roms/gba/A%d.gba", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	next, err := Scan(c.root)
	if err != nil {
		t.Fatal(err)
	}
	s.Replace(next)
	w = call(s, "GET", "/games?system=gba", tv1, "")
	if json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Games) != pageSize || p.Next == "" {
		t.Fatal(w.Body)
	}
	if w = call(s, "GET", "/games?cursor="+p.Next, tv1, ""); w.Code != 400 {
		t.Fatal(w.Code)
	}
	w = call(s, "GET", "/games?system=gba&cursor="+p.Next, tv1, "")
	if json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Games) != 1 || p.Games[0].ID != id || p.Next != "" {
		t.Fatal(w.Body)
	}
}
func TestLaunch(t *testing.T) {
	s, c, _ := fixture(t)
	now := time.Unix(1, 0)
	l := &launches{now: func() time.Time { return now }}
	post := func(token, id, req string) *httptest.ResponseRecorder {
		return call(s, "POST", "/launches", token, fmt.Sprintf(`{"game_id":"%s","request_id":"%s"}`, id, req))
	}
	id := c.games[1].ID
	if w := post(tv1, id, "a"); w.Code != 503 || !strings.Contains(w.Body.String(), "host_offline") {
		t.Fatal(w.Body)
	}
	s.host = l
	if w := post(tv1, c.games[0].ID, "a"); w.Code != 422 {
		t.Fatal(w.Body)
	}
	if w := post(tv1, "../../foo", "a"); w.Code != 404 {
		t.Fatal(w.Body)
	}
	if w := call(s, "POST", "/launches", tv1, `{"request_id":"a","game_id":"abc","command":"foo"}`); w.Code != 400 {
		t.Fatal(w.Body)
	}
	prepare := func(key string) launch {
		w := post(tv1, id, key)
		var out launch
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.ID == "" || out.App != "Iglo game session" {
			t.Fatal(w.Body)
		}
		return out
	}
	a := prepare("a")
	if prepare("a") != a {
		t.Fatal("retry changed launch")
	}
	cancel := func(token string) {
		if w := call(s, "DELETE", "/launches/"+a.ID, token, ""); w.Code != 204 {
			t.Fatal(w.Code)
		}
	}
	cancel(tv2)
	if _, ok := l.claim("two", a.ID, c); ok {
		t.Fatal("wrong TV claimed")
	}
	if post(tv2, id, "a").Code != 409 {
		t.Fatal("wrong TV cancelled")
	}
	cancel(tv1)
	if _, ok := l.claim("one", a.ID, c); ok {
		t.Fatal("cancelled launch claimed")
	}
	a = prepare("b")
	now = now.Add(time.Minute)
	if _, ok := l.claim("one", a.ID, c); ok {
		t.Fatal("expired launch claimed")
	}
	a = prepare("c")
	var wg sync.WaitGroup
	var count atomic.Int32
	for range 20 {
		wg.Go(func() {
			if _, ok := l.claim("one", a.ID, c); ok {
				count.Add(1)
			}
		})
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatal(count.Load())
	}
	now = now.Add(time.Hour)
	cancel(tv1)
	if post(tv2, id, "d").Code != 409 {
		t.Fatal("running session released")
	}
	l.finished(a.ID)
	prepare("d")
}
