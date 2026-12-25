package trialhost

import (
	"context"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
)

type fakeLease struct{ cancelled atomic.Bool }

func (*fakeLease) Prepare(string, string, runner.Game) (string, error) { return "id", nil }
func (f *fakeLease) Ready(ctx context.Context, id string) bool {
	return ctx.Err() == nil && id == "id" && !f.cancelled.Load()
}
func (f *fakeLease) Cancel(string, string) { f.cancelled.Store(true) }
func (*fakeLease) Close()                  {}

func TestSerialGeneration(t *testing.T) {
	ctx := t.Context()
	done := make(chan error, 1)
	var starts atomic.Int32
	f := new(fakeLease)
	s := &Supervisor{ctx: ctx, device: "test", used: map[string]bool{},
		selectGame: func(string) (runner.Game, error) { return "roms/gb/game.gb", nil },
		provision: func(context.Context, runner.Game, bool) (generation, error) {
			starts.Add(1)
			return generation{f, func(ctx context.Context) error {
				select {
				case <-ctx.Done():
					return runner.ErrHost
				case err := <-done:
					return err
				}
			}}, nil
		}}
	if _, err := s.Prepare(ctx, "other", "a", "one", false); err != runner.ErrHost {
		t.Fatal("other TV accepted")
	}
	for range 2 {
		if id, err := s.Prepare(ctx, "test", "a", "one", false); err != nil || id != "id" {
			t.Fatal("retry failed")
		}
	}
	if _, err := s.Prepare(ctx, "test", "a", "two", false); err != runner.ErrBusy {
		t.Fatal("other title accepted")
	}
	if _, err := s.Prepare(ctx, "test", "b", "one", false); err != runner.ErrBusy {
		t.Fatal("concurrent launch accepted")
	}
	s.Cancel("other", "id")
	s.Cancel("test", "other")
	if f.cancelled.Load() {
		t.Fatal("other reservation cancelled")
	}
	s.Cancel("test", "id")
	if !f.cancelled.Load() {
		t.Fatal("reservation not cancelled")
	}
	done <- nil
	if s.Wait() != nil || starts.Load() != 1 {
		t.Fatal("wrong number of generations")
	}
	if _, err := s.Prepare(ctx, "test", "a", "one", false); err != runner.ErrBusy {
		t.Fatal("completed replay accepted")
	}
	f = new(fakeLease)
	if _, err := s.Prepare(ctx, "test", "b", "one", false); err != nil {
		t.Fatal(err)
	}
	done <- runner.ErrHost
	if s.Wait() == nil {
		t.Fatal("unsafe exit accepted")
	}
	if _, err := s.Prepare(ctx, "test", "c", "one", false); err != runner.ErrHost || starts.Load() != 2 {
		t.Fatal("reused failed host")
	}
}

func TestCancellationDuringSelection(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := &Supervisor{ctx: t.Context(), device: "test", used: map[string]bool{}, selectGame: func(string) (runner.Game, error) { cancel(); return "roms/gb/game.gb", nil }}
	if _, err := s.Prepare(ctx, "test", "a", "game", false); err != runner.ErrHost || len(s.used) > 0 {
		t.Fatal("allocated after cancellation")
	}
}

func TestGenerationTemplate(t *testing.T) {
	prev, next := strings.Repeat("a", 32), strings.Repeat("b", 32)
	input := "iglo_gba_" + prev + " " + labBase + "/" + prev + "/claim:/run/iglo-claim:ro"
	got, err := render(input, labBase+"/"+prev, labBase+"/"+next)
	if err != nil || got != strings.ReplaceAll(input, prev, next) {
		t.Fatal("wrong binding")
	}
	for _, bad := range []string{"", input + input, strings.TrimSuffix(input, "ro") + "rw"} {
		if _, err := render(bad, labBase+"/"+prev, labBase+"/"+next); err == nil {
			t.Fatal("accepted ambiguous seed")
		}
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if !validProfile(dir, uint32(os.Getuid())) {
		t.Fatal("private profile rejected")
	}
	if err := os.Symlink(dir, dir+"/alias"); err != nil {
		t.Fatal(err)
	}
	if validProfile(dir+"/alias", uint32(os.Getuid())) {
		t.Fatal("linked profile accepted")
	}
}

func TestRelaunchWaitsForCleanup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var started atomic.Int32
	first := make(chan struct{})
	second := make(chan struct{})
	s := &Supervisor{ctx: ctx, device: "tv", used: map[string]bool{},
		selectGame: func(string) (runner.Game, error) { return "roms/gba/Example.gba", nil },
		provision: func(context.Context, runner.Game, bool) (generation, error) {
			gate := first
			if started.Add(1) == 2 {
				gate = second
			}
			return generation{new(fakeLease), func(ctx context.Context) error {
				select {
				case <-ctx.Done():
					return runner.ErrHost
				case <-gate:
					return nil
				}
			}}, nil
		}}
	if _, err := s.Prepare(ctx, "tv", "one", "game", false); err != nil {
		t.Fatal(err)
	}
	s.Cancel("tv", "wrong")
	if _, err := s.Prepare(ctx, "tv", "two", "game", false); err != runner.ErrBusy {
		t.Fatal("unrelated cancel affected release")
	}
	s.Cancel("tv", "id")
	timeout, stop := context.WithTimeout(ctx, 10*time.Millisecond)
	defer stop()
	if _, err := s.Prepare(timeout, "tv", "two", "game", false); err != runner.ErrHost || started.Load() != 1 {
		t.Fatal("started before retirement")
	}
	result := make(chan error, 1)
	go func() { _, err := s.Prepare(ctx, "tv", "two", "game", false); result <- err }()
	close(first)
	if err := <-result; err != nil || started.Load() != 2 {
		t.Fatal("relaunch failed", err)
	}
	close(second)
	if s.Wait() != nil {
		t.Fatal("teardown failed")
	}
}
