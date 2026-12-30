package broker

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
	"github.com/NickBevers/iglo-games/internal/trial"
)

var cid = strings.Repeat("0", 23) + "-" + strings.Repeat("A", 26)

type checkpointHost struct {
	fakeHost
	name, id string
	paused   bool
}

func (h *checkpointHost) Prepare(_ context.Context, _, _, _ string, auto bool, boot ...string) (string, error) {
	if !auto || len(boot) != 1 {
		return "", trial.ErrRequest
	}
	h.id = boot[0]
	return reservationID, nil
}
func (h *checkpointHost) Checkpoints(d, g string) ([]Checkpoint, error) {
	list := make([]Checkpoint, 94)
	for i := range list {
		list[i] = Checkpoint{ID: cid, Name: strings.Repeat("<", 40), Kind: checkpoint.Manual, Created: time.Now().UTC()}
	}
	return list, nil
}
func (h *checkpointHost) DeleteCheckpoint(d, g, id string) error {
	h.id = id
	return checkpoint.ErrMissing
}
func (h *checkpointHost) SaveCheckpoint(_ context.Context, d, l, name string) (Checkpoint, error) {
	h.name = name
	return Checkpoint{ID: cid, Kind: checkpoint.Manual, Name: name, Created: time.Now().UTC()}, nil
}
func (h *checkpointHost) LoadCheckpoint(_ context.Context, d, l, id string) error {
	h.id = id
	return checkpoint.ErrCore
}
func (h *checkpointHost) Pause(_ context.Context, d, l string, p bool) (bool, error) {
	h.paused = p
	return true, nil
}

func TestCheckpointPackets(t *testing.T) {
	h := new(checkpointHost)
	send := func(q string) string { return dispatch(t.Context(), h, q) }
	if got := send("prepare tv r " + game + " autosave " + cid); got != "ok "+reservationID || h.id != cid {
		t.Fatal(got)
	}
	h.id = ""
	if got := send("load tv " + reservationID + " " + cid); got != "core_mismatch" || h.id != cid {
		t.Fatal(got)
	}
	h.id = ""
	if got := send("delete tv " + game + " " + cid); got != "checkpoint_missing" || h.id != cid {
		t.Fatal(got)
	}
	if got := send("pause tv " + reservationID + " true"); got != "ok true" || !h.paused {
		t.Fatal(got)
	}
	if got := send("pause tv " + reservationID + " false"); got != "ok true" || h.paused {
		t.Fatal(got)
	}
	list := send("checkpoints tv " + game)
	var entries []Checkpoint
	if len(list) <= maxReply || len(list) > maxListReply || json.Unmarshal([]byte(strings.TrimPrefix(list, "ok ")), &entries) != nil || len(entries) != 94 {
		t.Fatal("list truncated")
	}
	name := strings.Repeat("雪", 40)
	q := "save " + strings.Repeat("v", 128) + " " + strings.Repeat("A", 128) + " " + base64.RawURLEncoding.EncodeToString([]byte(name))
	if len(q) != maxPacket || !strings.HasPrefix(send(q), "ok ") || h.name != name {
		t.Fatal("max packet")
	}
	if got := send("save tv " + reservationID); !strings.HasPrefix(got, "ok ") || h.name != "" {
		t.Fatal(got)
	}
	for _, q := range []string{"save tv " + reservationID + " #", "save tv " + reservationID + " YQ==", "save tv " + reservationID + " YQ\n", "load tv " + reservationID + " ../x", "delete tv " + game + " x", "checkpoints tv " + game + " extra", "pause tv " + reservationID + " 1", "prepare tv r " + game + " autosave x"} {
		if got := send(q); got != "invalid_request" {
			t.Error(q, got)
		}
	}
	if replyError("invalid_request") != trial.ErrUnavailable {
		t.Fatal("old supervisor")
	}
	for _, err := range []error{checkpoint.ErrSpace, checkpoint.ErrCore, checkpoint.ErrLimit, checkpoint.ErrMissing, checkpoint.ErrName, trial.ErrLaunch, trial.ErrUnavailable} {
		if replyError(errorCode(err)) != err {
			t.Fatal(err)
		}
	}
}
