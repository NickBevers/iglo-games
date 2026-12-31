package tv

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/NickBevers/iglo-games/internal/broker"
)

func libraryRoot(t *testing.T, names ...string) *os.Root {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(dir+"/roms/gba", 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := os.WriteFile(dir+"/roms/gba/"+name, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

func TestFlatGolden(t *testing.T) {
	c, err := Scan(libraryRoot(t, "Sky Pebble (USA).gba", "Sky Pebble (Japan).gba"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(c, map[string]string{"one": tv1})
	if err != nil {
		t.Fatal(err)
	}
	got := call(s, "GET", "/games?system=gba&q=sky", tv1, "").Body.String()
	if got != `{"games":[{"id":"J79GUm8KQw8mpLavfPYiLXA9b2ek4JW-3twWuNPY2Ec","system_id":"gba","title":"Sky Pebble","full_title":"Sky Pebble (Japan)","has_cover":false},{"id":"cwlUetAaEEM4teaxmuFsOn3m3nDOFE_W8UpWfxnQqWw","system_id":"gba","title":"Sky Pebble","full_title":"Sky Pebble (USA)","has_cover":false}],"next_cursor":""}
` {
		t.Fatal(got)
	}
}

func catalogService(t *testing.T, root *os.Root, index string) *Service {
	t.Helper()
	c, err := ScanWithIndex(root, index)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(c, map[string]string{"one": tv1})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const exampleIndex = `{"version":1,"systems":{"gba":{"files":{
 "Sky Pebble (USA).gba":{"g":"pebble","t":"Stone Sky","c":"action","l":"USA","n":["Rock Cloud"]},
 "Tumbled Stone (Japan).gba":{"g":"pebble","t":"Stone Sky","c":"action","l":"Japan","n":["Rock Cloud"]}
}}}}`

func writeIndex(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestMissingLibraryIndex(t *testing.T) {
	root := libraryRoot(t, "Sky Pebble (USA).gba", "Sky Pebble (Japan).gba")
	s := catalogService(t, root, t.TempDir()+"/missing.json")
	for query, want := range map[string]int{"Pebble": 1, "Japan%29.gba": 0, "gba": 0} {
		w := call(s, "GET", "/games?grouped=1&q="+query, tv1, "")
		var p struct{ Games []groupedGame }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Games) != want || want == 1 && p.Games[0].Versions != 2 {
			t.Fatal(query, w.Body)
		}
	}
}

func TestGrouped(t *testing.T) {
	root := libraryRoot(t, "Sky Pebble (USA).gba", "Sky Pebble (USA) (Rev 2).gba", "Tumbled Stone (Japan).gba", "Sky Pebble (Beta).gba", "Zest (Demo).gba")
	path := t.TempDir() + "/index.json"
	writeIndex(t, path, exampleIndex)
	s := catalogService(t, root, path)
	defaultID := opaque("gba/Sky Pebble (USA) (Rev 2).gba")
	for _, query := range []string{"", "&q=rock+cloud", "&q=Tumbled", "&q=USA", "&q=Stone", "&q=Japan%29", "&system=gba&category=all"} {
		w := call(s, "GET", "/games?grouped=1"+query, tv1, "")
		var p struct {
			Grouped bool
			Games   []groupedGame
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || !p.Grouped || len(p.Games) != 1 {
			t.Fatal(w.Body)
		}
		g := p.Games[0]
		if g.ID != defaultID || g.Versions != 4 || g.Title != "Stone Sky" || g.Category != "other" || g.Version != "USA, revision 2" {
			t.Fatal(g)
		}
	}
	id := opaque("gba/Tumbled Stone (Japan).gba")
	versions := "/games/" + id + "/versions"
	w := call(s, "GET", versions, tv1, "")
	var v struct{ Versions []versionGame }
	if json.Unmarshal(w.Body.Bytes(), &v) != nil || len(v.Versions) != 4 || v.Versions[0].ID != defaultID || !v.Versions[0].Default || v.Versions[2].ID != id || v.Versions[2].Default || !strings.Contains(v.Versions[3].Version, "Beta") {
		t.Fatal(w.Body)
	}
	if w := call(s, "GET", "/systems/gba/categories", tv1, ""); w.Body.String() != `{"categories":[{"id":"all","label":"All games","count":1}]}`+"\n" {
		t.Fatal(w.Body)
	}
	s.pick = func(n int) int {
		if n != 1 {
			t.Fatal(n)
		}
		return n - 1
	}
	for _, route := range []string{"/random", "/random?system=gba", "/random?system=gba&category=extras"} {
		w := call(s, "GET", route, tv1, "")
		var got struct{ Game groupedGame }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || (got.Game.ID == defaultID) == strings.HasSuffix(route, "extras") {
			t.Fatal(w.Body)
		}
	}
	for _, route := range []string{"/games?grouped=1", versions, "/random", "/systems/gba/categories"} {
		if call(s, "GET", route, "", "").Code != 401 || call(s, "GET", route, tv1, "x").Code != 400 {
			t.Error(route)
		}
	}
	for _, route := range []string{"/games?grouped=1&category=all", "/games?category=all&system=gba", "/games?grouped=1&system=unknown", "/games?grouped=1&system=gba&category=unknown", "/games?grouped=1&q=" + strings.Repeat("q", 513), "/games?grouped=2", "/random?category=extras", "/random?system=missing", "/random?system=gba&category=unknown", versions + "?bad=1"} {
		if call(s, "GET", route, tv1, "").Code != 400 {
			t.Error(route)
		}
	}
	for _, route := range []string{"/systems/unknown/categories", "/games/unknown/versions", "/random?system=gba&category=sports"} {
		if call(s, "GET", route, tv1, "").Code != 404 {
			t.Error(route)
		}
	}
}

func TestGroupedCursor(t *testing.T) {
	names := []string{"Sky Pebble (USA).gba"}
	for i := range 50 {
		names = append(names, fmt.Sprintf("Sky %03d.gba", i))
	}
	root := libraryRoot(t, names...)
	path := t.TempDir() + "/index.json"
	writeIndex(t, path, exampleIndex)
	s := catalogService(t, root, path)
	flat := "/games?system=gba&q=sky"
	grouped := flat + "&grouped=1&category=all"
	cursor := func(route string) string {
		w := call(s, "GET", route, tv1, "")
		var p page
		if json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Games) != 48 || p.Next == "" {
			t.Fatal(w.Body)
		}
		return "&cursor=" + p.Next
	}
	old, newCursor := cursor(flat), cursor(grouped)
	invalid := func(route string) {
		w := call(s, "GET", route, tv1, "")
		if w.Code != 400 || w.Body.String() != `{"error":"invalid_cursor"}`+"\n" {
			t.Fatal(w.Body)
		}
	}
	invalid(flat + newCursor)
	invalid(grouped + old)
	invalid(flat + "&grouped=1" + newCursor)
	invalid(strings.Replace(grouped, "sky", "sk", 1) + newCursor)
	for i := range 2 {
		if i == 1 {
			writeIndex(t, path, strings.ReplaceAll(exampleIndex, "Rock Cloud", "Sky Mist"))
		}
		next, err := ScanWithIndex(root, path)
		if err != nil {
			t.Fatal(err)
		}
		s.Replace(next)
		if call(s, "GET", flat+old, tv1, "").Code != 200 {
			t.Fatal("flat cursor lost")
		}
		if i == 0 {
			var p page
			w := call(s, "GET", grouped+newCursor, tv1, "")
			if json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Games) != 3 || p.Next != "" {
				t.Fatal(w.Body)
			}
		} else {
			invalid(grouped + newCursor)
		}
	}
}

func TestVersionLimit(t *testing.T) {
	var names []string
	for i := range 105 {
		names = append(names, fmt.Sprintf("Pebble (USA) (Rev %d).gba", i))
	}
	s := catalogService(t, libraryRoot(t, names...), "")
	s.versions = &versionClient{data: broker.Versions{Times: make([]broker.SaveTimes, 100)}}
	w := call(s, "GET", "/games/"+opaque("gba/"+names[0])+"/versions", tv1, "")
	var page struct {
		Versions []versionGame
		Saves    string
	}
	if json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Saves != "unknown" || len(page.Versions) != 100 || page.Versions[0].ID != opaque("gba/"+names[104]) {
		t.Fatal(w.Code)
	}
}

func TestGroupedReload(t *testing.T) {
	a := libraryRoot(t, "Stone (USA).gba", "Stone (Japan).gba")
	b := libraryRoot(t, "Mist.gba")
	s := catalogService(t, a, "")
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 100 {
				w := call(s, "GET", "/games?grouped=1", tv1, "")
				var p struct{ Games []groupedGame }
				if json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Games) != 1 {
					t.Error(w.Body)
					return
				}
				g := p.Games[0]
				if !(g.Title == "Stone" && g.Versions == 2 && g.ID == opaque("gba/Stone (USA).gba") || g.Title == "Mist" && g.Versions == 1 && g.ID == opaque("gba/Mist.gba")) {
					t.Error(g)
					return
				}
			}
		})
	}
	for i := range 40 {
		c, err := Scan([]*os.Root{a, b}[i%2])
		if err != nil {
			t.Fatal(err)
		}
		s.Replace(c)
	}
	wg.Wait()
}

func TestRandomByGroup(t *testing.T) {
	s := catalogService(t, libraryRoot(t, "Air (USA).gba", "Air (World).gba", "Breeze.gba", "Cloud (Sample).gba"), "")
	s.pick = func(n int) int {
		if n != 2 {
			t.Fatalf("expected two groups, got %d", n)
		}
		return 1
	}
	w := call(s, "GET", "/random?system=gba&category=all", tv1, "")
	var result struct{ Game groupedGame }
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Game.ID != opaque("gba/Breeze.gba") {
		t.Fatal(w.Body)
	}
}
