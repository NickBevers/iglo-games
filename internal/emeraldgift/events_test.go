package emeraldgift_test

import (
	"bytes"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NickBevers/iglo-games/internal/emeraldgift"
	"github.com/NickBevers/iglo-games/internal/events"
	"github.com/NickBevers/iglo-games/internal/savefile"
)

func TestEventCopy(t *testing.T) {
	library, profile := t.TempDir(), t.TempDir()
	const rom = "roms/gba/Game.gba"
	const folder = "/Pokémon Event Distributions/Event Files/Released/Gen 3/ENG/Wondercards/"
	const id = "aurora-ticket"
	g := events.Open(library, profile, "game", rom)
	data, a, m, sea := emeraldgift.Fixtures(t)
	put := func(path string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	main := profile + "/saves/mGBA/Game.srm"
	event := profile + "/event-saves/mGBA/Game.srm"
	put(main, data)
	before, err := os.Stat(main)
	if err != nil {
		t.Fatal(err)
	}
	asset := library + folder + "E - Item AuroraTicket (ENG) (UK).wc3"
	put(asset, a)
	put(library+folder+"E - Item MysticTicket 2005 (ENG) (US).wc3", m)
	header := func(code string) { put(library+"/"+rom, append(make([]byte, 0xac), code...)) }
	header("BPRE")
	if list, err := g.List(); err != nil || len(list.Events) != 0 || g.Supported() {
		t.Fatal(list, err)
	}
	if _, err := g.Import(id, ""); !errors.Is(err, events.ErrMissing) || !errors.Is(err, emeraldgift.ErrROM) {
		t.Fatal(err)
	}
	header("BPEE")
	if list, err := g.List(); err != nil || len(list.Events) != 3 || list.Events[2].ID != "eon-ticket" || list.EventSave || list.Events[0].ID != id || list.Events[1].ID != "mystic-ticket" {
		t.Fatal(list, err)
	}
	put(library+"/Pokémon Event Distributions/Community Packs/Old Sea Map ENG (unofficial) (E).wc3", sea)
	if list, err := g.List(); err != nil || len(list.Events) != 4 || list.Events[2].ID != "old-sea-map" {
		t.Fatal(list, err)
	}
	put(asset, m)
	if _, err := g.Import(id, ""); !errors.Is(err, events.ErrMissing) || !errors.Is(err, emeraldgift.ErrCard) {
		t.Fatal(err)
	}
	put(asset, a)
	v, err := g.Import("old-sea-map", "")
	if err != nil || v.(events.Preview).Title != "Old Sea Map" {
		t.Fatal(v, err)
	}
	v, err = g.Import(id, "")
	if err != nil {
		t.Fatal(err)
	}
	p := v.(events.Preview)
	if len(p.Changes) != 4 || !strings.Contains(p.Changes[2], "Clear") || !strings.Contains(p.Changes[3], "full") {
		t.Fatal(p)
	}
	if _, err = os.Stat(event); !os.IsNotExist(err) {
		t.Fatal("preview wrote the copy")
	}
	err = savefile.Guard(profile, func() error {
		var e error
		v, e = g.Import(id, p.Digest)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	if list, err := g.List(); err != nil || !list.EventSave {
		t.Fatal(list, err)
	}
	want, err := emeraldgift.ApplyAurora(data, a)
	if err != nil {
		t.Fatal(err)
	}
	check := func(path string, want []byte) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal(path, err)
		}
	}
	check(event, want)
	check(main, data)
	if _, err = g.Import("mystic-ticket", ""); !errors.Is(err, emeraldgift.ErrWaiting) {
		t.Fatal(err)
	}
	tmp := filepath.Dir(event) + "/.iglo-gift-" + rand.Text()
	put(tmp, nil)
	if err = savefile.Guard(profile, func() error { return g.Store.Restore(v.(events.Applied).Backup) }); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatal("stale file survived recovery")
	}
	check(event, data)
	check(main, data)
	v, err = g.Import("old-sea-map", "")
	if err != nil {
		t.Fatal(err)
	}
	digest := v.(events.Preview).Digest
	if err = savefile.Guard(profile, func() error { _, e := g.Import("old-sea-map", digest); return e }); err != nil {
		t.Fatal(err)
	}
	if want, err = emeraldgift.ApplySeaMap(data, sea); err != nil {
		t.Fatal(err)
	}
	check(event, want)
	check(main, data)
	after, err := os.Stat(main)
	if err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("main save touched")
	}
}
