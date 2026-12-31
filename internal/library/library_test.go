package library

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func build(names ...string) *Library {
	var files []File
	for _, n := range names {
		files = append(files, File{"gba", n + ".gba", n})
	}
	return Build(files, nil)
}

func TestPreference(t *testing.T) {
	l := build("The Pébble (USA) (Rev 2)", "Pebble, The (USA) (Rev 10)", "Pebble (World)", "Pebble (Australia)", "Pebble (Europe) (Fr,De)", "Pebble (Europe) (En,Fr)", "Pebble (USA) (Beta)", "Pebble (Japan) (Rev 3)")
	if len(l.Games) != 1 {
		t.Fatal(len(l.Games))
	}
	g := l.Games[0]
	if g.Category != "other" || len(g.Versions) != 8 {
		t.Fatal(g)
	}
	for i, label := range []string{"USA, revision 10", "USA, revision 2", "World", "Europe, En,Fr", "Australia", "Japan, revision 3", "Europe, Fr,De", "USA, Beta"} {
		if g.Versions[i].Label != label {
			t.Error(i, g.Versions)
		}
	}
	for _, tag := range []string{"Beta 2", "Possible Proto", "Sample", "Demo", "Kiosk", "Pirate", "Aftermarket", "Homebrew", "Hack", "Unl", "b", "Wi-Fi Kiosk", "GBA WinterJam", "Save Data", "Program", "Debug", "Test Program", "Tech Demo", "Multicart Rip", "Spaceworld"} {
		if build("Cloud (" + tag + ")").Games[0].Category != "extras" {
			t.Error(tag)
		}
	}
	discs := build("Orb (Disc 2)", "Orb (Disc 1)")
	if len(discs.ByFile) != 2 || len(discs.Games[0].Versions) != 1 || discs.Games[0].Versions[0].ID != "Orb (Disc 1)" {
		t.Fatal(discs)
	}
}

func TestDefaultRelease(t *testing.T) {
	for _, pair := range [][2]string{
		{"X (USA)", "X (USA) (Virtual Console)"},
		{"X (USA)", "X (USA) (LodgeNet)"},
		{"X (USA)", "X (USA) (Bonus Disc)"},
		{"X (USA)", "X (USA) (Rev 9) (GameCube)"},
		{"X (World)", "X (USA) (Demo)"},
		{"X (USA) (LodgeNet)", "X (World)"},
		{"X (World) (Demo)", "X (USA) [b]"},
	} {
		g := build(pair[1], pair[0]).Games[0]
		if len(g.Versions) != 2 || g.Versions[0].ID != pair[0] {
			t.Error(pair, g.Versions)
		}
	}
}

func TestCategories(t *testing.T) {
	var games []*Game
	add := func(id string, n int) {
		for range n {
			games = append(games, &Game{Category: id})
		}
	}
	add("action", 7)
	add("sports", 7)
	add("adventure", 6)
	add("shooting", 1)
	add("fighting", 1)
	add("racing", 3)
	add("strategy", 1)
	add("japan", 7)
	add("extras", 6)
	cats := categories(games)
	if fmt.Sprint(cats) != "[{all All games 33} {action Action 15} {sports Sports 10} {other Other games 1} {japan Japan only 7}]" {
		t.Fatal(cats)
	}
	games = nil
	add("action", 7)
	add("platform", 6)
	add("other", 20)
	add("extras", 7)
	add("japan", 6)
	if cats := categories(games); fmt.Sprint(cats) != "[{all All games 39} {extras Extras 7}]" {
		t.Fatal(cats)
	}
}

func TestJapan(t *testing.T) {
	l := build("Air (Japan)", "Air (USA) (Demo)", "Rain (Japan) (En)", "Mist (Japan)", "Mist (France)", "Cloud (Japan, Asia)", "Wind (Japan) (Ja)")
	for _, g := range l.Games {
		if (g.Category == "japan") != (g.Title == "Air" || g.Title == "Wind") {
			t.Error(g)
		}
	}
}

func TestCapacity(t *testing.T) {
	var files []File
	for _, s := range []string{"gb", "gbc", "gba", "nds", "n64", "gc"} {
		for i := range 5000 {
			files = append(files, File{s, fmt.Sprintf("Pebble %d (USA) (Rev 2).%s", i, s), fmt.Sprint(s, "/", i)})
		}
	}
	start := time.Now()
	l := Build(files, nil)
	if len(l.Games) != 30000 || len(l.Categories) != 6 || time.Since(start) > 30*time.Second {
		t.Fatal(len(l.Games), time.Since(start))
	}
	t.Log(time.Since(start))
}

func TestPrivateLibrary(t *testing.T) {
	dir := os.Getenv("IGLO_LIBRARY_CHECK")
	if dir == "" {
		t.Skip()
	}
	idx, err := readIndex(filepath.Join(dir, "index.json"))
	if err != nil {
		t.Fatal("invalid index")
	}
	data, err := os.ReadFile(filepath.Join(dir, "names.txt"))
	if err != nil {
		t.Fatal("cannot read names")
	}
	var files []File
	counts := map[string]int{}
	for line := range strings.Lines(string(data)) {
		s, n, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "/")
		if !ok {
			t.Fatal("invalid names")
		}
		if _, ok := idx[s]; ok {
			files = append(files, File{s, n, line})
			counts[s]++
		}
	}
	lib := Build(files, idx)
	for s, cats := range lib.Categories {
		groups, versions := 0, 0
		for _, g := range lib.Games {
			if g.System == s {
				groups++
				versions += len(g.Versions)
			}
		}
		t.Logf("%s files=%d groups=%d versions=%d all=%d categories=%d", s, counts[s], groups, versions, cats[0].Count, len(cats))
	}
}
