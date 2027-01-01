package trialhost

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
	"github.com/NickBevers/iglo-games/internal/events"
	"github.com/NickBevers/iglo-games/internal/pokemongift"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/savefile"
)

func TestEventAdmission(t *testing.T) {
	const rom runner.Game = "roms/nds/Test.nds"
	ctx := t.Context()
	done := make(chan struct{})
	s := Supervisor{device: "tv", ctx: ctx, profile: t.TempDir(), library: t.TempDir(), cores: t.TempDir(), coreUID: uint32(os.Getuid()), used: map[string]bool{},
		selectGame: func(id string) (runner.Game, error) {
			if id != "game" {
				return "", runner.ErrMissing
			}
			return rom, nil
		},
		provision: func(context.Context, runner.Game, bool) (generation, error) {
			return generation{new(fakeLease), func(context.Context) error { <-done; return nil }}, nil
		}}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(s.cores+"/"+rom.CoreFile(), []byte("core"), 0600))
	must(os.MkdirAll(s.library+"/roms/nds", 0700))
	must(os.WriteFile(s.library+"/"+string(rom), append(make([]byte, 12), "CPUE"...), 0600))
	q := events.Request{Verb: "events", Game: "game"}
	if _, err := s.Event("other", q); err != runner.ErrHost {
		t.Fatal(err)
	}
	if _, err := s.Event("tv", events.Request{Verb: "events", Game: "unknown"}); err != runner.ErrMissing {
		t.Fatal(err)
	}
	if _, err := s.Prepare(ctx, "tv", "r", "game", false, "event"); err != savefile.ErrMissing {
		t.Fatal(err)
	}
	must(os.MkdirAll(s.profile+"/event-saves/nds", 0700))
	must(os.WriteFile(s.profile+"/event-saves/nds/Test.srm", nil, 0600))
	broken, err := s.Event("tv", q)
	must(err)
	if !broken.(events.List).EventSave {
		t.Error("damaged save hidden")
	}
	if _, err = s.Prepare(ctx, "tv", "r", "game", false, "event"); err != savefile.ErrUnsupported {
		t.Fatal(err)
	}
	must(os.WriteFile(s.profile+"/event-saves/nds/Test.srm", make([]byte, pokemongift.SaveSize), 0600))
	v, err := s.Event("tv", q)
	must(err)
	if !v.(events.List).EventSave {
		t.Fatal(v)
	}
	must(os.WriteFile(s.profile+"/state", []byte("state"), 0600))
	core, err := s.version(rom)
	must(err)
	for _, save := range []string{"", "event"} {
		store, key, err := s.saveStore(rom, save)
		must(err)
		e, err := store.Add(key, "state", checkpoint.Manual, "slot", core, time.Now())
		must(err)
		store.Close()
		boot := []string{e.ID}
		if save == "" {
			boot = append(boot, "event")
		}
		if _, err = s.Prepare(ctx, "tv", "r", "game", true, boot...); err != checkpoint.ErrMissing {
			t.Fatal(err)
		}
	}
	if len(s.used) != 0 {
		t.Fatal("provisioned invalid launch")
	}
	q.Verb, q.ID = "preview", "azure-flute"
	if _, err = s.Event("tv", q); err != events.ErrMissing {
		t.Fatal(err)
	}
	for _, suffix := range []string{".edit", ".admission"} {
		if _, err = os.Lstat(s.profile + suffix); !os.IsNotExist(err) {
			t.Fatal("preview touched disk", suffix, err)
		}
	}
	must(savefile.Guard(s.profile, func() error {
		for _, verb := range []string{"apply", "restore", "preview"} {
			q.Verb = verb
			if _, err := s.Event("tv", q); err != runner.ErrBusy {
				t.Fatal(verb, err)
			}
		}
		return nil
	}))
	must(s.withAdmission(savefile.Preview, func() error {
		if _, err := os.Lstat(s.profile + ".admission"); !os.IsNotExist(err) {
			t.Fatal("preview took a marker")
		}
		if _, err := s.Prepare(ctx, "tv", "r", "game", false); err != runner.ErrBusy {
			t.Fatal(err)
		}
		return nil
	}))
	must(s.withAdmission(savefile.Guard, func() error {
		if _, err := savefile.EditProfile(s.profile, "Test.srm", "digest", pokemongift.SaveSize, nil); err != savefile.ErrBusy {
			t.Fatal(err)
		}
		if _, err := s.Prepare(ctx, "tv", "r", "game", false); err != runner.ErrBusy {
			t.Fatal(err)
		}
		if _, err := os.Stat(s.profile + ".admission"); err != nil {
			t.Fatal(err)
		}
		return nil
	}))
	if _, err = os.Stat(s.profile + ".admission"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	must(os.Mkdir(s.profile+".admission", 0700))
	q.Verb = "preview"
	if _, err = s.Event("tv", q); err != runner.ErrBusy {
		t.Fatal(err)
	}
	must(os.Remove(s.profile + ".admission"))
	_, err = s.Prepare(ctx, "tv", "r", "game", false, "event")
	must(err)
	defer func() { close(done); must(s.Wait()) }()
	if _, err = s.Prepare(ctx, "tv", "r", "game", false); err != runner.ErrBusy {
		t.Fatal(err)
	}
	for i := range 2 {
		if i == 1 {
			s.Cancel("tv", "id")
		}
		for _, verb := range []string{"preview", "apply", "restore"} {
			q.Verb = verb
			q.Digest = strings.Repeat("0", 64)
			if _, err = s.Event("tv", q); err != runner.ErrBusy {
				t.Fatal(verb, err)
			}
		}
	}
}

func TestFirstGiftHistory(t *testing.T) {
	s := Supervisor{device: "tv", profile: t.TempDir(), historyDir: replayDir(t)}
	id := strings.Repeat("A", 43)
	q := events.Request{Verb: "apply", Game: id, ID: "azure-flute", Digest: strings.Repeat("0", 64)}
	store := events.Open(t.TempDir(), s.profile, id, "roms/nds/Test.nds").Store
	dir := s.profile + "/event-saves/nds"
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// Stand in for the distribution while creating the event file on disk.
	apply := func(string, string) (any, error) {
		return events.Applied{}, os.WriteFile(dir+"/Test.srm", make([]byte, pokemongift.SaveSize), 0600)
	}
	gift := func() {
		t.Helper()
		if _, err := s.importGift(q, store, apply); err != nil {
			t.Fatal(err)
		}
	}
	gift()
	if ids, err := s.Recent("tv"); err != nil || len(ids) != 1 || ids[0] != id+":event" {
		t.Fatal(ids, err)
	}
	s.record("tv", id, "")
	gift()
	if ids, err := s.Recent("tv"); err != nil || len(ids) != 2 || ids[0] != id || ids[1] != id+":event" {
		t.Fatal(ids, err)
	}
}
