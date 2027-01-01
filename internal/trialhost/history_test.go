package trialhost

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/NickBevers/iglo-games/internal/pokemongift"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/trial"
)

func TestHistoryBoundToSupervisorDevice(t *testing.T) {
	s := &Supervisor{device: "one"}
	if _, err := s.Recent("one"); err != errors.ErrUnsupported {
		t.Fatal("lab history enabled")
	}
	if err := s.RemoveRecent("one", strings.Repeat("A", 43), ""); err != errors.ErrUnsupported {
		t.Fatal(err)
	}
	s.historyDir = replayDir(t)
	id := strings.Repeat("A", 43)
	s.record("two", id, "")
	if _, err := s.Recent("two"); err != runner.ErrHost {
		t.Fatal("other TV accepted")
	}
	if ids, err := s.Recent("one"); err != nil || len(ids) != 0 {
		t.Fatal("other TV recorded")
	}
	s.record("one", id, "")
	if err := s.RemoveRecent("two", id, ""); err != runner.ErrHost {
		t.Fatal(err)
	}
	restarted := &Supervisor{device: "one", historyDir: s.historyDir}
	if ids, err := restarted.Recent("one"); err != nil || len(ids) != 1 || ids[0] != id {
		t.Fatal("history lost on restart")
	}
}

// A real lease installs the production callback. The fake supervisor
// substitutes for Wolf's successful transfer or an unused admission.
func TestHistoryWaitsForHandoff(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "recent-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	uid := uint32(os.Getuid())
	if uid == 0 {
		uid = 1000
	}
	const rom runner.Game = "roms/nds/Example.nds"
	if os.MkdirAll(dir+"/roms/nds", 0700) != nil || os.WriteFile(dir+"/"+string(rom), append(make([]byte, 12), "CPUE"...), 0600) != nil {
		t.Fatal("fixture")
	}
	if os.MkdirAll(dir+"/event-saves/nds", 0700) != nil || os.WriteFile(dir+"/event-saves/nds/Example.srm", make([]byte, pokemongift.SaveSize), 0600) != nil {
		t.Fatal("fixture")
	}
	s := &Supervisor{ctx: t.Context(), device: "tv", library: dir, profile: dir, historyDir: replayDir(t), used: map[string]bool{},
		selectGame: func(string) (runner.Game, error) { return rom, nil },
	}
	id := strings.Repeat("A", 43)
	for i, handedOff := range []bool{false, true} {
		runDir := dir + "/" + strings.Repeat(string(rune('a'+i)), 32)
		if os.Mkdir(runDir, 0700) != nil {
			t.Fatal("generation")
		}
		s.cores, s.coreUID = runDir+"/cores", uint32(os.Getuid())
		if os.Mkdir(s.cores, 0700) != nil || os.WriteFile(s.cores+"/"+rom.CoreFile(), nil, 0600) != nil {
			t.Fatal("core")
		}
		lease, err := trial.NewLease("tv", trial.Run{ClientID: 42, UID: uid, Library: dir, RunDir: runDir, Profile: runDir + "/profile", ImageID: "sha256:" + strings.Repeat("1", 64)})
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		s.provision = func(context.Context, runner.Game, bool) (generation, error) {
			return generation{lease, func(ctx context.Context) error {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-done:
					return nil
				}
			}}, nil
		}
		if _, err := s.Prepare(t.Context(), "tv", strconv.Itoa(i), id, false, "event"); err != nil {
			t.Fatal(err)
		}
		if ids, err := s.Recent("tv"); err != nil || len(ids) != 0 {
			t.Fatal("recorded before handoff")
		}
		if handedOff {
			if lease.HandedOff == nil {
				t.Fatal("missing handoff callback")
			}
			lease.HandedOff()
		}
		close(done)
		if err := s.Wait(); err != nil {
			t.Fatal(err)
		}
		ids, err := s.Recent("tv")
		if err != nil || !handedOff && len(ids) != 0 || handedOff && (len(ids) != 1 || ids[0] != id+":event") {
			t.Fatal("wrong history after handoff", err)
		}
	}
}
