package checkpoint

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const game = "u_bUoaPnnGRs6SuuExUb_JJkKaIUZLiSWAQHhv1ivwU"
const folder = "checkpoints/" + game + "/"

var core = strings.Repeat("a", 64)
var start = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) *Store {
	t.Helper()
	profile := t.TempDir()
	must(t, syscall.Mkfifo(filepath.Join(profile, "fifo"), 0600))
	s, err := Open(profile)
	must(t, err)
	t.Cleanup(func() { must(t, s.Close()) })
	must(t, s.root.WriteFile("source", []byte("original"), 0600))
	return s
}

func add(t *testing.T, s *Store, k Kind, when time.Time) Entry {
	t.Helper()
	e, err := s.Add(game, "source", k, "  save  ", core, when)
	must(t, err)
	if e.Name != "save" || e.Kind != k || !when.Equal(e.Created) || e.Core != core || !validID.MatchString(e.ID) {
		t.Fatal(e)
	}
	return e
}

func list(t *testing.T, s *Store, n int) []Entry {
	t.Helper()
	entries, err := s.List(game)
	must(t, err)
	if len(entries) != n {
		t.Fatalf("got %d entries, want %d", len(entries), n)
	}
	for i := 1; i < len(entries); i++ {
		if entries[i-1].Created.Before(entries[i].Created) {
			t.Fatal("order")
		}
	}
	return entries
}

func TestGameID(t *testing.T) {
	id, err := GameID("roms/snes/Mario.sfc")
	must(t, err)
	if id != game {
		t.Fatalf("catalog ID %q", id)
	}
	for _, rom := range []string{"roms/../x", "/roms/s/f", "roms/s/f/x", "roms/s/", "s/f"} {
		if _, err := GameID(rom); err != ErrInvalid {
			t.Fatal(rom, err)
		}
	}
}

func TestStore(t *testing.T) {
	s := setup(t)
	list(t, s, 0)
	if _, err := s.root.Lstat("checkpoints"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	e := add(t, s, Manual, start)
	if list(t, s, 1)[0] != e {
		t.Fatal(e)
	}
	for name, mode := range map[string]os.FileMode{"checkpoints": os.ModeDir | 0700, folder[:len(folder)-1]: os.ModeDir | 0700, folder + e.ID + ".json": 0600, folder + e.ID + ".state": 0600} {
		info, err := s.root.Lstat(name)
		must(t, err)
		if info.Mode() != mode {
			t.Fatal(name, info.Mode())
		}
	}
	original, err := s.root.Stat("source")
	must(t, err)
	state, err := s.root.Stat(folder + e.ID + ".state")
	must(t, err)
	if !os.SameFile(original, state) {
		t.Fatal("expected hard link")
	}
	got, err := s.Get(game, e.ID, core)
	must(t, err)
	if got != e {
		t.Fatal(got)
	}
	if _, err := s.Get(game, e.ID, strings.Repeat("b", 64)); err != ErrCore {
		t.Fatal(err)
	}
	must(t, s.root.Mkdir("saves", 0700))
	must(t, s.CopyState(game, e.ID, core, "saves/slot"))
	must(t, s.root.WriteFile("saves/slot", []byte("changed"), 0600))
	data, err := s.root.ReadFile(folder + e.ID + ".state")
	must(t, err)
	if string(data) != "original" {
		t.Fatal(string(data))
	}
	must(t, s.Delete(game, e.ID))
	list(t, s, 0)
	if err := s.Delete(game, e.ID); err != ErrMissing {
		t.Fatal(err)
	}
	if _, err := s.Get(game, e.ID, core); err != ErrMissing {
		t.Fatal(err)
	}
	for _, ext := range []string{".state", ".json"} {
		if _, err := s.root.Lstat(folder + e.ID + ext); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
}

func TestRing(t *testing.T) {
	s := setup(t)
	manual := add(t, s, Manual, start.Add(-48*time.Hour))
	add(t, s, Auto, start.Add(-24*time.Hour))
	hourly := add(t, s, Auto, start.Add(-24*time.Hour+time.Minute))
	add(t, s, Auto, start.Add(-50*time.Minute))
	latest := add(t, s, Auto, start.Add(-40*time.Minute))
	for i := range 15 {
		add(t, s, Auto, start.Add(time.Duration(i)*time.Second))
	}
	entries := list(t, s, 13)
	if entries[10] != latest || entries[11] != hourly || entries[12] != manual {
		t.Fatal(entries)
	}
	add(t, s, Auto, start.Add(time.Minute))
	list(t, s, 12)
	add(t, s, Auto, start.Add(-72*time.Hour))
	list(t, s, 13)
}

func TestManualLimit(t *testing.T) {
	s := setup(t)
	for range 50 {
		add(t, s, Manual, start)
	}
	if _, err := s.Add(game, "missing", Manual, "", core, start); err != ErrLimit {
		t.Fatal(err)
	}
	add(t, s, Auto, start)
	add(t, s, Undo, start)
	list(t, s, 52)
}

func TestNames(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{
		{"", nil}, {"  a  ", nil}, {strings.Repeat("界", 40), nil}, {strings.Repeat("x", 41), ErrName},
		{strings.Repeat("🐧", 31), ErrName}, {"\xff", ErrName}, {"\n", ErrName}, {"a\u2028", ErrName}, {"\u2029b", ErrName}, {"\x7f", ErrName},
	} {
		_, err := clean(tc.name)
		if err != tc.want {
			t.Errorf("%q: %v", tc.name, err)
		}
	}
}

func TestBroken(t *testing.T) {
	for _, bad := range []string{"syntax", "oversize", "unknown", "duplicate", "null", "id", "invalid UTF8", "missing json", "missing state", "json link", "state link", "json fifo", "state fifo"} {
		t.Run(bad, func(t *testing.T) {
			s := setup(t)
			e := add(t, s, Auto, start)
			meta, state := folder+e.ID+".json", folder+e.ID+".state"
			data, err := s.root.ReadFile(meta)
			must(t, err)
			body := string(data)
			switch bad {
			case "syntax":
				body = "{"
			case "oversize":
				body += strings.Repeat(" ", 4096)
			case "unknown":
				body = body[:len(body)-1] + `,"extra":1}`
			case "duplicate":
				body = body[:len(body)-1] + `,"name":"save"}`
			case "null":
				body = strings.Replace(body, `"save"`, "null", 1)
			case "id":
				body = strings.Replace(body, e.ID, add(t, s, Manual, start).ID, 1)
			case "invalid UTF8":
				body = strings.Replace(body, "save", "\xff", 1)
			default:
				name := meta
				if strings.Contains(bad, "state") {
					name = state
				}
				must(t, s.root.Remove(name))
				if strings.HasSuffix(bad, "link") {
					must(t, s.root.Symlink("../../source", name))
				}
				if strings.HasSuffix(bad, "fifo") {
					must(t, s.root.Rename("fifo", name))
				}
			}
			if body != string(data) {
				must(t, s.root.WriteFile(meta, []byte(body), 0600))
			}
			if bad == "id" {
				list(t, s, 1)
			} else {
				list(t, s, 0)
			}
			if _, err := s.Get(game, e.ID, core); err == nil || strings.HasPrefix(bad, "missing") && err != ErrMissing {
				t.Fatal(err)
			}
		})
	}
}

func TestPaths(t *testing.T) {
	s := setup(t)
	must(t, s.root.Symlink("source", "link"))
	must(t, s.root.Symlink(".", "alias"))
	for _, source := range []string{"fifo", "link", "alias/source", "../source", "/source", "checkpoints"} {
		if _, err := s.Add(game, source, Auto, "", core, start); err == nil {
			t.Fatal(source)
		}
	}
	e := add(t, s, Auto, start)
	for _, dest := range []string{"fifo", "link", "alias/slot", "../slot", "/slot", "game.srm"} {
		if err := s.CopyState(game, e.ID, core, dest); err == nil {
			t.Fatal(dest)
		}
	}
	if _, err := s.List("../bad"); err != ErrInvalid {
		t.Fatal(err)
	}
	if err := s.Delete(game, "../bad"); err != ErrInvalid {
		t.Fatal(err)
	}
	if _, err := s.Get(game, e.ID, "bad"); err != ErrInvalid {
		t.Fatal(err)
	}
	must(t, s.root.Rename("checkpoints", "real"))
	must(t, s.root.Symlink("real", "checkpoints"))
	if _, err := s.List(game); err == nil {
		t.Fatal("directory link")
	}
}

func TestOrphans(t *testing.T) {
	s := setup(t)
	e := add(t, s, Manual, start)
	state := folder + e.ID + ".state"
	must(t, s.root.Remove(folder+e.ID+".json"))
	tmp := folder + ".tmp-old"
	must(t, s.root.WriteFile(tmp, nil, 0600))
	for _, name := range []string{state, tmp} {
		must(t, s.root.Chtimes(name, start, start))
	}
	add(t, s, Auto, start.Add(time.Hour))
	for _, name := range []string{state, tmp} {
		_, err := s.root.Stat(name)
		must(t, err)
	}
	add(t, s, Auto, start.Add(2*time.Hour))
	for _, name := range []string{state, tmp} {
		if _, err := s.root.Stat(name); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(name, err)
		}
	}
}

func TestCopyFallback(t *testing.T) {
	s := setup(t)
	must(t, s.root.Chmod("source", 0644))
	e := add(t, s, Manual, start)
	must(t, s.root.WriteFile("source", []byte("changed"), 0644))
	name := folder + e.ID + ".state"
	info, err := s.root.Stat(name)
	must(t, err)
	data, err := s.root.ReadFile(name)
	must(t, err)
	if info.Mode() != 0600 || string(data) != "original" {
		t.Fatal(info.Mode(), string(data))
	}
	if err := publish(s.root, "source", strings.NewReader("short"), 10); err == nil {
		t.Fatal("short copy")
	}
	data, err = s.root.ReadFile("source")
	must(t, err)
	if string(data) != "changed" {
		t.Fatal(string(data))
	}
}

func TestConcurrentDelete(t *testing.T) {
	s := setup(t)
	e := add(t, s, Manual, start)
	done := make(chan error, 1)
	go func() { done <- s.Delete(game, e.ID) }()
	_, err := s.Add(game, "source", Auto, "", core, start)
	must(t, <-done)
	must(t, err)
	if list(t, s, 1)[0].Kind != Auto {
		t.Fatal("lost save")
	}
}

func TestCopySpace(t *testing.T) {
	s := setup(t)
	e := add(t, s, Manual, start)
	s.Reserve = ^uint64(0)
	if _, err := s.Add(game, "source", Auto, "", core, start.Add(time.Minute)); err != ErrSpace {
		t.Errorf("save %v", err)
	}
	if err := s.CopyState(game, e.ID, core, "slot1000"); err != ErrSpace {
		t.Fatal(err)
	}
	if _, err := s.root.Stat("slot1000"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestUndoRetention(t *testing.T) {
	s := setup(t)
	for i := range 10 {
		add(t, s, Auto, start.Add(time.Duration(i)))
	}
	for i := range 12 {
		add(t, s, Undo, start.Add(time.Duration(i+1)*time.Hour))
	}
	entries := list(t, s, 20)
	if entries[9].Created != start.Add(3*time.Hour) || entries[10].Kind != Auto {
		t.Fatal(entries)
	}
}

func TestUndoCountsAsAutomatic(t *testing.T) {
	s := setup(t)
	add(t, s, Undo, start)
	times, err := s.Times(game, "saves/Orb.srm", uint32(os.Getuid()), false, nil)
	must(t, err)
	if times.Auto != start || !times.Manual.IsZero() {
		t.Fatal(times)
	}
}
