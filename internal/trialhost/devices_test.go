package trialhost

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/history"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/trial"
)

func TestDeviceConfig(t *testing.T) {
	owner := factory{device: "tv", seed: trial.Run{ClientID: 1, Profile: "/state/1/Iglo game session"}}
	legacy, err := DeviceRuns(owner.device, owner.seed, nil)
	if err != nil || len(legacy) != 1 || legacy["tv"].ClientID != 1 || legacy["tv"].PairedIDs != nil {
		t.Fatal("changed legacy config")
	}
	tv, phone := Device{"tv", 1}, Device{"phone", 2}
	for _, devices := range [][]Device{
		{}, {phone}, {{"tv", 3}, phone}, {tv, {"tv", 2}}, {tv, {"phone", 1}}, {tv, {"phone", 0}},
		{tv, {"bad name", 2}}, {tv, {strings.Repeat("x", 129), 2}}, {tv, phone, {"a", 3}, {"b", 4}, {"c", 5}},
	} {
		if _, err := DeviceRuns(owner.device, owner.seed, devices); err != runner.ErrHost {
			t.Errorf("accepted %v", devices)
		}
	}
	for _, devices := range [][]Device{{tv}, {phone, tv}, {phone, tv, {"a", 3}, {"b", 4}}} {
		members, err := DeviceRuns(owner.device, owner.seed, devices)
		if err != nil || len(members) != len(devices) {
			t.Fatal("valid config rejected")
		}
		for _, d := range devices {
			f := members[d.Name]
			if f.ClientID != d.ClientID || f.Profile != owner.seed.Profile || len(f.PairedIDs) != len(devices) || !slices.Contains(f.PairedIDs, d.ClientID) {
				t.Fatal("wrong run identity")
			}
		}
	}
}

func TestSharedProfile(t *testing.T) {
	ctx := t.Context()
	done := make(chan struct{})
	lease := new(fakeLease)
	s := &Supervisor{ctx: ctx, device: "tv", historyDir: replayDir(t), used: map[string]bool{},
		selectGame: func(string) (runner.Game, error) { return "roms/gb/game.gb", nil },
		members: map[string]provisioner{"phone": func(context.Context, runner.Game, bool) (generation, error) {
			return generation{lease, func(context.Context) error {
				select {
				case <-done:
				case <-ctx.Done():
				}
				return nil
			}}, nil
		}}}
	id, err := s.Prepare(ctx, "phone", "request", "game", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range []string{"request", "other"} {
		if _, err := s.Prepare(ctx, "tv", request, "game", false); err != runner.ErrBusy {
			t.Fatal("TV did not get busy")
		}
	}
	s.Cancel("tv", id)
	if lease.cancelled.Load() {
		t.Fatal("TV cancelled phone")
	}
	s.Cancel("phone", id)
	if !lease.cancelled.Load() {
		t.Fatal("phone could not cancel")
	}
	draining, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if _, err := s.Prepare(draining, "tv", "next", "game"); err != runner.ErrBusy {
		t.Fatal("TV did not get busy while phone drained")
	}
	close(done)
	if err := s.Wait(); err != nil {
		t.Fatal(err)
	}
	first, second := strings.Repeat("A", 43), strings.Repeat("E", 43)
	s.record("tv", first)
	s.record("phone", second)
	for _, device := range []string{"tv", "phone"} {
		ids, err := s.Recent(device)
		if err != nil || !slices.Equal(ids, []string{second, first}) {
			t.Fatalf("wrong history for %s", device)
		}
	}
	if ids, err := history.Recent(s.historyDir, "phone"); err != nil || len(ids) != 0 {
		t.Fatal("separate phone history")
	}
}
