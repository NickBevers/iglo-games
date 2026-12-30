package tv

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/broker"
	"github.com/NickBevers/iglo-games/internal/checkpoint"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/trial"
)

type checkpointClient struct {
	fakeBroker
	entries      []broker.Checkpoint
	name, cid    string
	paused, menu bool
}

func (c *checkpointClient) Checkpoints(_ context.Context, d, g string) ([]broker.Checkpoint, error) {
	c.device, c.game = d, g
	return c.entries, c.err
}
func (c *checkpointClient) DeleteCheckpoint(_ context.Context, d, g, id string) error {
	c.device, c.game, c.cid = d, g, id
	return c.err
}
func (c *checkpointClient) SaveCheckpoint(_ context.Context, d, l, name string) (broker.Checkpoint, error) {
	c.device, c.id, c.name = d, l, name
	return c.entries[0], c.err
}
func (c *checkpointClient) LoadCheckpoint(_ context.Context, d, l, id string) error {
	c.device, c.id, c.cid = d, l, id
	return c.err
}
func (c *checkpointClient) Pause(_ context.Context, d, l string, p bool) (bool, error) {
	c.device, c.id, c.paused = d, l, p
	return p || c.menu, c.err
}

func TestCheckpointRoutes(t *testing.T) {
	plain, c, _ := fixture(t)
	b := new(checkpointClient)
	s, err := NewBrokered(c, map[string]string{"one": tv1}, b)
	if err != nil {
		t.Fatal(err)
	}
	game := c.games[0].ID
	launch := strings.Repeat("B", 26)
	cid := strings.Repeat("1", 23) + "-" + strings.Repeat("A", 26)
	list := "/games/" + game + "/checkpoints"
	save := "/launches/" + launch + "/checkpoints"
	load := "/launches/" + launch + "/checkpoint-load"
	pause := "/launches/" + launch + "/pause"
	if w := call(plain, "GET", list, tv1, ""); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := call(s, "GET", list, tv2, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	check := func(method, path, data string, status int, want string) {
		t.Helper()
		w := call(s, method, path, tv1, data)
		if w.Code != status || strings.TrimSpace(w.Body.String()) != want {
			t.Fatalf("%s %s got %d %q", method, path, w.Code, w.Body.String())
		}
	}
	check("GET", list, "", 200, `{"checkpoints":[]}`)
	if b.game != game || b.device != "one" {
		t.Fatal("wrong selection")
	}
	b.entries = []broker.Checkpoint{{ID: cid, Kind: checkpoint.Manual, Name: "slot", Created: time.Unix(0, 0).UTC(), Compatible: true}}
	entry := `{"id":"` + cid + `","kind":"manual","name":"slot","created_at":"1970-01-01T00:00:00Z","compatible":true}`
	check("GET", list, "", 200, `{"checkpoints":[`+entry+`]}`)
	check("DELETE", list+"/"+cid, "", 204, "")
	if b.cid != cid {
		t.Fatal("wrong delete")
	}
	check("POST", save, "", 201, entry)
	check("POST", save, `{"name":"slot"}`, 201, entry)
	if b.name != "slot" || b.id != launch {
		t.Fatal("wrong save")
	}
	b.cid = ""
	check("POST", load, `{"checkpoint_id":"`+cid+`"}`, 204, "")
	if b.cid != cid || b.id != launch {
		t.Fatal("wrong load")
	}
	check("POST", pause, "", 200, `{"paused":true}`)
	if !b.paused {
		t.Fatal("default pause")
	}
	check("POST", pause, `{"paused":false}`, 200, `{"paused":false}`)
	b.menu = true
	check("POST", pause, `{"paused":false}`, 200, `{"paused":true}`)
	b.menu = false
	if b.paused {
		t.Fatal("resume")
	}
	boot := `{"request_id":"r","game_id":"` + game + `","checkpoint_id":"` + cid + `"`
	invalid := `{"error":"invalid_request"}`
	check("POST", "/launches", boot+"}", 400, invalid)
	boot += `,"auto_save":true}`
	check("POST", "/launches", boot, 200, `{"id":"`+launch+`","app":"Iglo game session"}`)
	if !b.autoSave || b.boot != cid {
		t.Fatal("missing checkpoint")
	}
	for _, p := range []string{save, load, pause, "/launches"} {
		for _, data := range []string{`{"unknown":true}`, "{}{}", "null", "{}" + strings.Repeat(" ", 2047)} {
			check("POST", p, data, 400, invalid)
		}
	}
	check("POST", load, "", 400, invalid)
	check("POST", load, `{"checkpoint_id":"../bad"}`, 400, invalid)
	check("POST", pause, `{"paused":null}`, 400, invalid)
	check("POST", pause, `{"paused":true,"paused":false}`, 400, invalid)
	check("DELETE", list+"/bad", "", 400, invalid)
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{checkpoint.ErrSpace, 507, "disk_full"}, {trial.ErrLaunch, 404, "launch_missing"}, {runner.ErrMissing, 404, "game_missing"}, {checkpoint.ErrMissing, 404, "checkpoint_missing"},
		{checkpoint.ErrCore, 409, "core_mismatch"}, {checkpoint.ErrLimit, 409, "checkpoint_limit"}, {runner.ErrBusy, 409, "session_busy"},
		{checkpoint.ErrName, 400, "invalid_name"}, {trial.ErrUnavailable, 422, "checkpoints_unavailable"}, {context.DeadlineExceeded, 503, "host_offline"},
	} {
		b.err = tc.err
		data, _ := json.Marshal(map[string]string{"error": tc.code})
		check("POST", save, "", tc.status, string(data))
		if tc.err == checkpoint.ErrSpace || tc.err == checkpoint.ErrCore || tc.err == checkpoint.ErrMissing || tc.err == trial.ErrUnavailable {
			check("POST", "/launches", boot, tc.status, string(data))
		}
	}
	legacy, err := NewBrokered(c, map[string]string{"one": tv1}, new(fakeBroker))
	if err != nil {
		t.Fatal(err)
	}
	if w := call(legacy, "GET", list, tv1, ""); w.Code != 422 {
		t.Fatal(w.Code)
	}
}
