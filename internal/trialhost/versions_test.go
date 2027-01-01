package trialhost

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/tv"
)

func versionFixture(t *testing.T, rom runner.Game) (*Supervisor, []string) {
	t.Helper()
	id, err := checkpoint.GameID(string(rom))
	if err != nil {
		t.Fatal(err)
	}
	return &Supervisor{device: "one", profile: t.TempDir(), profileUID: uint32(os.Getuid()), coreUID: uint32(os.Getuid()), historyDir: replayDir(t), active: &attempt{}, selectGame: func(string) (runner.Game, error) { return rom, nil }}, []string{id}
}

func writeBattery(t *testing.T, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	size := 8192
	if strings.Contains(name, "Mupen64Plus-Next") {
		size = 296960
	}
	data := make([]byte, size)
	copy(data, "pebble")
	if err := os.WriteFile(name, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestVersionConsoles(t *testing.T) {
	for game, folder := range map[runner.Game]string{
		"roms/gb/Orb.gb": "gb/Gambatte", "roms/gbc/Orb.gbc": "gbc/Gambatte",
		"roms/gba/Orb.gba": "mGBA", "roms/nds/Orb.nds": "nds", "roms/nds/Orb.IDS": "ids",
		"roms/n64/Orb.z64": "Mupen64Plus-Next", "roms/gc/Orb.rvz": "", "roms/3ds/Orb.3ds": "",
	} {
		s, ids := versionFixture(t, game)
		if _, err := s.Versions("two", ids); err == nil || s.Choose("two", ids, false) == nil {
			t.Fatal("wrong TV")
		}
		v, err := s.Versions("one", ids)
		if err != nil || (v.Times == nil) != (folder == "") {
			t.Fatal(game, v, err)
		}
		if files, err := os.ReadDir(s.profile); err != nil || len(files) != 0 {
			t.Fatal("created folders")
		}
		if folder == "" {
			continue
		}
		main := s.profile + "/saves/" + folder + "/Orb.srm"
		if folder == "ids" {
			folder = "nds"
		}
		event := s.profile + "/event-saves/" + folder + "/Orb.srm"
		writeBattery(t, event)
		v, err = s.Versions("one", ids)
		if err != nil || len(v.Times) != 1 || v.Times[0].Event.IsZero() || !v.Times[0].Save.IsZero() {
			t.Fatal(game, v, err)
		}
		writeBattery(t, main)
		if err := s.Choose("one", ids, false); err != nil {
			t.Fatal(err)
		}
		v, err = s.Versions("one", ids)
		if err != nil || len(v.Times) != 1 || v.Times[0].Save.IsZero() || v.Chosen != ids[0] {
			t.Fatal(game, v, err)
		}
		s.profileUID++
		v, err = s.Versions("one", ids)
		if err != nil || v.Times != nil || v.Chosen != ids[0] {
			t.Fatal("owner", v, err)
		}
	}
}

func TestVersionCheckpointsReadOnly(t *testing.T) {
	const rom = "roms/gba/Orb.gba"
	s, ids := versionFixture(t, rom)
	store, err := checkpoint.Open(s.profile)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	store.Reserve = 0
	writeBattery(t, s.profile+"/slot")
	now := time.Unix(123456, 789).UTC()
	var metadata string
	for _, variant := range []string{"", "event"} {
		id, _ := checkpoint.SaveID(rom, variant)
		now = now.Add(time.Hour)
		e, err := store.Add(id, "slot", checkpoint.Manual, "Pebble", strings.Repeat("a", 64), now)
		if err != nil {
			t.Fatal(err)
		}
		metadata = s.profile + "/checkpoints/" + id + "/" + e.ID + ".json"
	}
	snapshot := func() map[string]os.FileInfo {
		result := map[string]os.FileInfo{}
		err := filepath.Walk(s.profile, func(p string, f os.FileInfo, err error) error {
			if err == nil {
				result[p] = f
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	v, err := s.Versions("one", ids)
	if err != nil || len(v.Times) != 1 || v.Times[0].Checkpoint != now || !v.Times[0].Save.IsZero() {
		t.Fatal(v, err)
	}
	writeBattery(t, s.profile+"/saves/mGBA/Orb.srm")
	writeBattery(t, s.profile+"/event-saves/mGBA/Orb.srm")
	before := snapshot()
	v, err = s.Versions("one", ids)
	if err != nil || len(v.Times) != 1 || v.Times[0].Checkpoint != now || v.Times[0].Save.IsZero() || v.Times[0].Event.IsZero() {
		t.Fatal(v, err)
	}
	after := snapshot()
	if len(before) != len(after) {
		t.Fatal("tree changed")
	}
	for p, a := range before {
		b := after[p]
		if b == nil || !os.SameFile(a, b) || a.ModTime() != b.ModTime() || a.Mode() != b.Mode() || a.Size() != b.Size() {
			t.Fatal(p)
		}
	}
	if err := os.WriteFile(metadata, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Versions("one", ids); err != nil || v.Times != nil {
		t.Fatal("broken metadata", v, err)
	}
}

func TestVersionBadPaths(t *testing.T) {
	for _, bad := range []string{"link", "parent", "directory", "empty", "unreadable", "hardlink"} {
		s, ids := versionFixture(t, "roms/gba/Orb.gba")
		p := s.profile + "/saves/mGBA/Orb.srm"
		writeBattery(t, s.profile+"/other")
		var err error
		if bad == "parent" {
			err = os.Symlink("missing", s.profile+"/saves")
		} else {
			if err = os.MkdirAll(filepath.Dir(p), 0700); err != nil {
				t.Fatal(err)
			}
			switch bad {
			case "link":
				err = os.Symlink(s.profile+"/other", p)
			case "directory":
				err = os.Mkdir(p, 0700)
			case "empty":
				err = os.WriteFile(p, nil, 0600)
			case "unreadable":
				err = os.WriteFile(p, []byte("x"), 0000)
			case "hardlink":
				err = os.Link(s.profile+"/other", p)
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		if v, err := s.Versions("one", ids); err != nil || v.Times != nil {
			t.Fatal(bad, v, err)
		}
	}
}

func TestVersionReplace(t *testing.T) {
	s, ids := versionFixture(t, "roms/gba/Orb.gba")
	p := s.profile + "/saves/mGBA/Orb.srm"
	writeBattery(t, p)
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 100 {
			if os.WriteFile(p+".new", append([]byte("orb"), make([]byte, 8189)...), 0600) != nil || os.Rename(p+".new", p) != nil {
				t.Error("replace")
				return
			}
		}
	})
	for range 100 {
		v, err := s.Versions("one", ids)
		if err != nil || len(v.Times) != 1 || v.Times[0].Save.IsZero() {
			t.Error("empty during replacement", v, err)
			break
		}
	}
	wg.Wait()
}

func TestVersionSelection(t *testing.T) {
	const rom = "roms/gba/Orb.gba"
	s, ids := versionFixture(t, rom)
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, name := range []string{"Orb.gba", "Orb.zip", "Orb.sav", "Orb.gba.txt", "Orb#.gba"} {
		writeBattery(t, root.Name()+"/roms/gba/"+name)
		if name != "Orb.gba" {
			id, _ := checkpoint.GameID("roms/gba/" + name)
			ids = append(ids, id)
		}
	}
	c, err := tv.Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	writeBattery(t, s.profile+"/saves/mGBA/Orb.srm")
	var calls int
	s.selectGame = func(id string) (runner.Game, error) { calls++; return c.Selection(id) }
	if err := s.Choose("one", ids, false); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
	v, err := s.Versions("one", ids)
	if err != nil || v.Chosen != ids[0] || len(v.Times) != len(ids) || v.Times[0].Save.IsZero() {
		t.Fatal(v, err)
	}
	late, _ := checkpoint.GameID("roms/gba/Late.gba")
	writeBattery(t, root.Name()+"/roms/gba/Late.gba")
	writeBattery(t, s.profile+"/saves/mGBA/Late.srm")
	v, err = s.Versions("one", append(ids, late))
	if err != nil || v.Chosen != ids[0] || v.Times != nil {
		t.Fatal(v, err)
	}
	if err := root.Remove(rom); err != nil {
		t.Fatal(err)
	}
	v, err = s.Versions("one", ids)
	if err != nil || v.Chosen != ids[0] || v.Times != nil {
		t.Fatal(v, err)
	}
	calls = 0
	if err := s.Choose("one", ids, true); err != nil || calls != 0 {
		t.Fatal(err, calls)
	}
}

func TestVersionBlankAndFuture(t *testing.T) {
	s, ids := versionFixture(t, "roms/gba/Orb.gba")
	p := s.profile + "/saves/mGBA/Orb.srm"
	writeBattery(t, p+".bak")
	writeBattery(t, strings.TrimSuffix(p, ".srm")+".sav")
	for _, file := range []string{p, s.profile + "/event-saves/mGBA/Orb.srm"} {
		writeBattery(t, file)
		if err := os.WriteFile(file, bytes.Repeat([]byte{255}, 131072), 0600); err != nil {
			t.Fatal(err)
		}
	}
	v, err := s.Versions("one", ids)
	if err != nil || len(v.Times) != 1 || !v.Times[0].Save.IsZero() || !v.Times[0].Event.IsZero() {
		t.Fatal(v, err)
	}
	writeBattery(t, p)
	future := time.Now().Add(25 * time.Hour)
	if err := os.Chtimes(p, future, future); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Versions("one", ids); err != nil || v.Times != nil {
		t.Fatal(v, err)
	}
}

func TestVersionCheckpointKindsAndLeftovers(t *testing.T) {
	s, ids := versionFixture(t, "roms/gba/Orb.gba")
	store, err := checkpoint.Open(s.profile)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	store.Reserve = 0
	writeBattery(t, s.profile+"/slot")
	now := time.Now().UTC()
	add := func(kind checkpoint.Kind, at time.Time) string {
		e, err := store.Add(ids[0], "slot", kind, "Orb", strings.Repeat("a", 64), at)
		if err != nil {
			t.Fatal(err)
		}
		return s.profile + "/checkpoints/" + ids[0] + "/" + e.ID
	}
	add(checkpoint.Manual, now)
	auto := now.Add(time.Minute)
	add(checkpoint.Auto, auto)
	gone := add(checkpoint.Auto, auto.Add(time.Minute))
	if err := os.Remove(gone + ".state"); err != nil {
		t.Fatal(err)
	}
	writeBattery(t, filepath.Dir(gone)+"/.tmp-pending")
	orphan := add(checkpoint.Auto, auto.Add(2*time.Minute))
	if err := os.Remove(orphan + ".json"); err != nil {
		t.Fatal(err)
	}
	v, err := s.Versions("one", ids)
	if err != nil || len(v.Times) != 1 || v.Times[0].Manual != now || v.Times[0].Auto != auto || v.Times[0].Checkpoint != auto {
		t.Fatal(v, err)
	}
	add(checkpoint.Auto, now.Add(25*time.Hour))
	if v, err := s.Versions("one", ids); err != nil || v.Times != nil {
		t.Fatal(v, err)
	}
}

func TestVersionScanDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const rom = "roms/gba/Orb.gba"
		s, ids := versionFixture(t, rom)
		second, _ := checkpoint.GameID("roms/gba/Wisp.gba")
		ids = append(ids, second)
		if err := s.Choose("one", ids, false); err != nil {
			t.Fatal(err)
		}
		s.selectGame = func(id string) (runner.Game, error) {
			if id == second {
				t.Fatal("scan continued past deadline")
			}
			time.Sleep(1500 * time.Millisecond)
			return rom, nil
		}
		v, err := s.Versions("one", ids)
		if err != nil || v.Chosen != ids[0] || v.Times != nil {
			t.Fatal(v, err)
		}
	})
}
