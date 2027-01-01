package broker

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/NickBevers/iglo-games/internal/runner"
)

var (
	game          = strings.Repeat("A", 43)
	reservationID = strings.Repeat("B", 26)
)

type fakeHost struct {
	prepare func(context.Context, string, string, string, bool) (string, error)
	cancel  func(string, string)
}

func (h fakeHost) Prepare(ctx context.Context, d, r, g string, autoSave bool, checkpointID ...string) (string, error) {
	return h.prepare(ctx, d, r, g, autoSave)
}

func (h fakeHost) Cancel(d, r string) { h.cancel(d, r) }

func TestProtocolRejectsMalformedRequests(t *testing.T) {
	// Any dispatch to a nil function fails the test.
	for _, q := range []string{
		"", "claim tv " + reservationID, "cancel tv", "cancel tv ../save",
		"cancel tv " + reservationID + " extra", "cancel tv " + reservationID + "\n",
		"prepare tv r /roms/gb/game.gb", "prepare tv r " + game + " x", "prepare tv r " + game + "\ncancel tv " + reservationID,
		"prepare tv " + strings.Repeat("x", 129) + " " + game, "prepare ../../ r " + game,
		"prepare tv r " + game[:42] + "B", "prepare tv r " + game[:42] + "\n",
		"prepare tv  " + game, "prepare tv r " + strings.Repeat("q", maxPacket),
	} {
		if got := dispatch(t.Context(), fakeHost{}, q); got != "invalid_request" {
			t.Errorf("%q returned %q", q, got)
		}
	}
}

func TestOnlyPublicErrorsCrossTheSocket(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{runner.ErrBusy, "session_busy"}, {runner.ErrBIOS, "fds_bios_missing_or_invalid"}, {runner.ErrCore, "core_missing"}, {runner.ErrMissing, "game_missing"},
		{runner.ErrHost, "host_offline"}, {errors.New("private path"), "host_offline"}, {nil, "host_offline"},
	} {
		h := fakeHost{prepare: func(context.Context, string, string, string, bool) (string, error) {
			if tc.err == nil {
				return "roms/private", nil
			}
			return "", fmt.Errorf("private path %w", tc.err)
		}}
		if got := dispatch(t.Context(), h, "prepare tv r "+game); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func TestUnsupportedPeerFailsClosed(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("Linux has peer credentials")
	}
	if _, err := NewClient("/run/broker.sock"); err == nil {
		t.Fatal("client without peer credentials")
	}
	if _, err := Listen("/run/broker.sock", 1000, fakeHost{}); err == nil {
		t.Fatal("listener without peer credentials")
	}
}

func TestPrepareForwardsAutosaveOptIn(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		h := fakeHost{prepare: func(_ context.Context, _, _, _ string, autoSave bool) (string, error) {
			if autoSave != enabled {
				t.Fatalf("autosave = %v, want %v", autoSave, enabled)
			}
			return reservationID, nil
		}}
		packet := "prepare tv r " + game
		if enabled {
			packet += " autosave"
		}
		if result := dispatch(t.Context(), h, packet); result != "ok "+reservationID {
			t.Fatal(result)
		}
	}
}
