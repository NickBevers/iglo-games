package trialhost

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/trial"
)

func TestCheckpointSupervisor(t *testing.T) {
	const rom runner.Game = "roms/gb/Test.gb"
	ctx := t.Context()
	done := make(chan struct{})
	s := Supervisor{device: "tv", ctx: ctx, profile: t.TempDir(), cores: t.TempDir(), used: map[string]bool{},
		selectGame: func(id string) (runner.Game, error) {
			switch id {
			case "game":
				return rom, nil
			case "cube":
				return "roms/gc/Test.rvz", nil
			default:
				return "", runner.ErrMissing
			}
		},
		provision: func(_ context.Context, _ runner.Game, auto bool) (generation, error) {
			if !auto {
				t.Error("missing opt in")
			}
			return generation{new(fakeLease), func(context.Context) error { <-done; return nil }}, nil
		}}
	if os.WriteFile(s.cores+"/"+rom.CoreFile(), []byte("core"), 0600) != nil || os.WriteFile(s.profile+"/state", []byte("save"), 0600) != nil {
		t.Fatal("fixture")
	}
	core, err := s.version(rom)
	if err != nil {
		t.Fatal(err)
	}
	store, key, err := s.store(rom)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	add := func(version string, delta time.Duration) string {
		e, err := store.Add(key, "state", checkpoint.Manual, "name", version, time.Now().Add(delta))
		if err != nil {
			t.Fatal(err)
		}
		return e.ID
	}
	old := add(strings.Repeat("a", 64), -time.Hour)
	first := add(core, 0)
	second := add(core, time.Hour)
	for _, tc := range []struct {
		device, game string
		err          error
	}{
		{"other", "game", runner.ErrHost}, {"tv", "missing", runner.ErrMissing}, {"tv", "cube", trial.ErrUnavailable},
	} {
		if _, err := s.Checkpoints(tc.device, tc.game); err != tc.err {
			t.Fatal(err)
		}
		if err := s.DeleteCheckpoint(tc.device, tc.game, old); err != tc.err {
			t.Fatal(err)
		}
	}
	if _, err := s.Prepare(ctx, "tv", "r", "cube", true, first); err != trial.ErrUnavailable {
		t.Fatal(err)
	}
	if _, err := s.Prepare(ctx, "tv", "r", "game", false, first); err != trial.ErrRequest {
		t.Fatal(err)
	}
	if _, err := s.Prepare(ctx, "tv", "r", "game", true, old); err != checkpoint.ErrCore {
		t.Fatal(err)
	}
	if _, err := s.Prepare(ctx, "tv", "r", "game", true, strings.Repeat("1", 23)+"-"+strings.Repeat("A", 26)); err != checkpoint.ErrMissing {
		t.Fatal(err)
	}
	if len(s.used) != 0 {
		t.Fatal("invalid boot provisioned")
	}
	defer func() {
		close(done)
		if err := s.Wait(); err != nil {
			t.Error(err)
		}
		if _, err := s.Pause(ctx, "tv", "id", true); err != trial.ErrLaunch {
			t.Error("finished launch", err)
		}
	}()
	for range 2 {
		if _, err := s.Prepare(ctx, "tv", "r", "game", true, first); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Prepare(ctx, "tv", "r", "game", true, second); err != runner.ErrBusy {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"tv", "other"}, {"other", "id"}} {
		d, id := pair[0], pair[1]
		if _, err := s.SaveCheckpoint(ctx, d, id, ""); err != trial.ErrLaunch {
			t.Fatal(err)
		}
		if err := s.LoadCheckpoint(ctx, d, id, old); err != trial.ErrLaunch {
			t.Fatal(err)
		}
		if _, err := s.Pause(ctx, d, id, true); err != trial.ErrLaunch {
			t.Fatal(err)
		}
	}
	if _, err := s.Prepare(ctx, "tv", "r", "game", true, old); err != runner.ErrBusy {
		t.Fatal(err)
	}
	if _, err := s.Pause(ctx, "tv", "id", true); err != trial.ErrUnavailable {
		t.Fatal(err)
	}
	list, err := s.Checkpoints("tv", "game")
	if err != nil || len(list) != 3 || list[0].ID != second || !list[1].Compatible || list[2].Compatible {
		t.Fatal(list, err)
	}
	for _, id := range []string{first, second, old} {
		if err := s.DeleteCheckpoint("tv", "game", id); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteCheckpoint("tv", "game", old); err != checkpoint.ErrMissing {
		t.Fatal(err)
	}
	if list, err := s.Checkpoints("tv", "game"); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
}

func TestPublicUndo(t *testing.T) {
	if got := publicCheckpoint(checkpoint.Entry{Kind: "undo"}, ""); got.Kind != checkpoint.Auto {
		t.Fatal(got)
	}
}
