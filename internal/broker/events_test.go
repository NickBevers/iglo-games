package broker

import (
	"context"
	"strings"
	"testing"

	"github.com/NickBevers/iglo-games/internal/events"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/savefile"
)

type eventHostStub struct {
	checkpointHost
	q    events.Request
	save string
}

func (h *eventHostStub) Event(d string, q events.Request) (any, error) {
	h.q = q
	if d != "tv" {
		return nil, runner.ErrHost
	}
	return events.Backups{Backups: []savefile.Backup{}}, nil
}
func (h *eventHostStub) Prepare(_ context.Context, _, _, _ string, auto bool, args ...string) (string, error) {
	h.save = strings.Join(args, " ")
	return reservationID, nil
}
func (h *eventHostStub) CheckpointsFor(d, g, save string) ([]Checkpoint, error) {
	h.save = save
	return []Checkpoint{}, nil
}
func (h *eventHostStub) DeleteCheckpointFor(d, g, id, save string) error { h.save = save; return nil }
func TestEventPackets(t *testing.T) {
	h := new(eventHostStub)
	send := func(q string) string { return dispatch(t.Context(), h, q) }
	base := " tv " + game
	sum := strings.Repeat("0", 64)
	for _, q := range []string{"events" + base, "preview" + base + " a", "apply" + base + " a " + sum, "backups" + base, "restore" + base + " id"} {
		if !strings.HasPrefix(send(q), "ok") || h.q.Game != game {
			t.Fatal(q)
		}
	}
	if send("events other "+game) != "host_offline" {
		t.Fatal("wrong device")
	}
	for _, q := range []string{"events" + base + " a", "apply" + base + " a", "preview" + base + " ../x", "restore" + base + " a b", "apply" + base + " a " + strings.Repeat("A", 64), "events tv x"} {
		if send(q) != "invalid_request" {
			t.Fatal(q)
		}
	}
	if eventError("invalid_request") != events.ErrUnavailable || dispatch(t.Context(), new(fakeHost), "events"+base) != "events_unavailable" {
		t.Fatal("old host")
	}
	for _, q := range []string{"prepare tv r " + game + " event", "checkpoints" + base + " event", "delete" + base + " " + cid + " event"} {
		h.save = ""
		if !strings.HasPrefix(send(q), "ok") || h.save != "event" {
			t.Fatal(q)
		}
	}
	if send("prepare tv r "+game+" autosave "+cid+" event") != "ok "+reservationID || h.save != cid+" event" {
		t.Fatal(h.save)
	}
}
