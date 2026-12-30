package events

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NickBevers/iglo-games/internal/pokemongift"
	"github.com/NickBevers/iglo-games/internal/savefile"
)

func put(t *testing.T, file string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestImport(t *testing.T) {
	g := Open(t.TempDir(), t.TempDir(), "game", "roms/nds/Test.nds")
	rom := g.library + "/" + g.rom
	adapter := registry[0]
	asset := g.library + "/" + distributions + adapter.Asset
	main := g.Store.Profile + "/saves/nds/Test.srm"
	list := func(n int, exists bool) {
		t.Helper()
		l, err := g.List()
		if err != nil || len(l.Events) != n || l.EventSave != exists {
			t.Fatal(l, err)
		}
	}
	rejects := func(expected string, want error) {
		t.Helper()
		if _, err := g.Import(adapter.ID, expected); !errors.Is(err, want) {
			t.Fatal(err, want)
		}
	}
	put(t, rom, append(make([]byte, 12), "CPUE"...))
	list(0, false)
	rejects("", ErrMissing)
	put(t, asset, make([]byte, adapter.Size))
	list(1, false)
	for _, code := range []string{"CPUJ", "CPUD", "CPU", "CPUP"} {
		put(t, rom, append(make([]byte, 12), code...))
		if code == "CPUP" {
			list(1, false)
		} else {
			list(0, false)
		}
	}
	rejects("", savefile.ErrMissing)
	put(t, main, []byte{0})
	rejects("", savefile.ErrUnsupported)
	data := make([]byte, pokemongift.SaveSize)
	put(t, main, data)
	rejects("", ErrMissing)
	if err := os.Remove(asset); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(rom, asset); err != nil {
		t.Fatal(err)
	}
	list(0, false)
	if err := os.Remove(asset); err != nil {
		t.Fatal(err)
	}
	put(t, asset, make([]byte, adapter.Size))
	// The real distribution is never part of a test fixture.
	defer func() { registry[0] = adapter }()
	registry[0].Apply = func(save, asset []byte) ([]byte, error) {
		if save[0] == 1 {
			return nil, pokemongift.ErrApplied
		}
		out := bytes.Clone(save)
		out[0] = 1
		return out, nil
	}
	preview := func() Preview {
		t.Helper()
		v, err := g.Import(adapter.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		return v.(Preview)
	}
	apply := registry[0].Apply
	registry[0].Apply = func(save, asset []byte) ([]byte, error) {
		put(t, main, bytes.Repeat([]byte{2}, len(data)))
		return apply(save, asset)
	}
	rejects("", savefile.ErrChanged)
	registry[0].Apply = apply
	put(t, main, data)
	p := preview()
	if !Digest.MatchString(p.Digest) || !strings.Contains(p.Changes[0], "main save") || !strings.Contains(p.Collect, "checkpoint") {
		t.Fatal(p)
	}
	list(1, false)
	rejects(strings.Repeat("0", 64), savefile.ErrChanged)
	data[1]++
	put(t, main, data)
	rejects(p.Digest, savefile.ErrChanged)
	before, err := os.Stat(main)
	if err != nil {
		t.Fatal(err)
	}
	p = preview()
	v, err := g.Import(adapter.ID, p.Digest)
	if err != nil {
		t.Fatal(err)
	}
	list(1, true)
	rejects("", pokemongift.ErrApplied)
	rejects(p.Digest, pokemongift.ErrApplied)
	if err = g.Store.Restore(v.(Applied).Backup); err != nil {
		t.Fatal(err)
	}
	if len(preview().Changes) != len(p.Changes)-1 {
		t.Fatal("second copy")
	}
	after, err := os.Stat(main)
	if err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("main save touched")
	}
	raw, err := os.ReadFile(main)
	if err != nil || !bytes.Equal(raw, data) {
		t.Fatal("main save changed")
	}
}
