package tv

import (
	"context"
	"strings"
	"testing"

	"github.com/NickBevers/iglo-games/internal/broker"
	"github.com/NickBevers/iglo-games/internal/events"
	"github.com/NickBevers/iglo-games/internal/pokemongift"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/savefile"
)

type eventClient struct {
	checkpointClient
	q       events.Request
	variant string
}

func (c *eventClient) Event(_ context.Context, d string, q events.Request) (any, error) {
	c.q = q
	c.device = d
	if c.err != nil {
		return nil, c.err
	}
	switch q.Verb {
	case "events":
		return events.List{Events: []events.Info{}, EventSave: true}, nil
	case "preview":
		return events.Preview{Digest: strings.Repeat("a", 64), Title: "Gift", Changes: []string{"Copy."}, Collect: "Shop."}, nil
	case "apply":
		return events.Applied{Backup: "abc", Collect: "Shop."}, nil
	case "backups":
		return events.Backups{Backups: []savefile.Backup{}}, nil
	case "restore":
		return nil, nil
	}
	return nil, runner.ErrHost
}
func (c *eventClient) CheckpointsFor(ctx context.Context, d, g, save string) ([]broker.Checkpoint, error) {
	c.variant = save
	return c.Checkpoints(ctx, d, g)
}
func (c *eventClient) DeleteCheckpointFor(ctx context.Context, d, g, id, save string) error {
	c.variant = save
	return c.DeleteCheckpoint(ctx, d, g, id)
}

func TestEventRoutes(t *testing.T) {
	_, c, _ := fixture(t)
	b := new(eventClient)
	s, err := NewBrokered(c, map[string]string{"one": tv1}, b)
	if err != nil {
		t.Fatal(err)
	}
	game := c.games[0].ID
	root := "/games/" + game
	list := root + "/events"
	preview := list + "/azure-flute/preview"
	apply := list + "/azure-flute/apply"
	backups := root + "/save-backups"
	restore := backups + "/abc/restore"
	sum := strings.Repeat("a", 64)
	payload := `{"digest":"` + sum + `"}`
	check := func(method, path, data string, status int, want string) {
		t.Helper()
		w := call(s, method, path, tv1, data)
		if w.Code != status || strings.TrimSpace(w.Body.String()) != want {
			t.Fatal(method, path, w.Code, w.Body.String())
		}
	}
	if w := call(s, "GET", list, tv2, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	check("GET", list, "", 200, `{"events":[],"event_save":true}`)
	for _, id := range []string{"azure-flute", "secret-key", "member-card", "oaks-letter"} {
		check("POST", list+"/"+id+"/preview", "{}", 200, `{"digest":"`+sum+`","title":"Gift","changes":["Copy."],"collect":"Shop."}`)
		check("POST", list+"/"+id+"/apply", payload, 200, `{"collect":"Shop.","backup_id":"abc"}`)
		if b.q.Game != game || b.q.ID != id || b.q.Digest != sum || b.device != "one" {
			t.Fatal(b.q)
		}
	}
	check("GET", backups, "", 200, `{"backups":[]}`)
	check("POST", restore, "", 204, "")
	invalid := `{"error":"invalid_request"}`
	for _, bad := range []string{"", "{}", "null", payload + "{}", strings.ToUpper(payload), `{"digest":null}`, `{"digest":"` + sum + `","digest":"` + sum + `"}`, `{"path":"x"}`} {
		check("POST", apply, bad, 400, invalid)
	}
	check("POST", preview, payload, 400, invalid)
	check("POST", restore, payload, 400, invalid)
	check("POST", list+"/bad_id/preview", "", 400, invalid)
	for _, tc := range []struct {
		err    error
		status int
	}{
		{runner.ErrBusy, 409}, {events.ErrPC, 409}, {events.ErrPocket, 409}, {events.ErrWaiting, 409}, {events.ErrNormal, 409}, {pokemongift.ErrSlotsFull, 409}, {pokemongift.ErrApplied, 409}, {savefile.ErrChanged, 409}, {savefile.ErrMissing, 404}, {events.ErrMissing, 404}, {savefile.ErrBackup, 404}, {runner.ErrMissing, 404}, {savefile.ErrUnsupported, 422}, {pokemongift.ErrUnsupported, 422}, {events.ErrUnavailable, 422}, {runner.ErrHost, 503},
	} {
		b.err = tc.err
		check("POST", preview, "", tc.status, `{"error":"`+tc.err.Error()+`"}`)
	}
	b.err = savefile.ErrUnsupported
	check("POST", list+"/aurora-ticket/preview", "", 422, `{"error":"emerald_save_unsupported","message":"Check the event save, or the main save before a first import. Continue the game and save normally."}`)
	b.err = nil
	b.id = strings.Repeat("B", 26)
	launch := `{"game_id":"` + game + `","request_id":"r","save":"event"}`
	check("POST", "/launches", launch, 200, `{"id":"`+b.id+`","app":"Iglo game session"}`)
	if b.boot != "event" {
		t.Fatal(b.boot)
	}
	check("POST", "/launches", strings.Replace(launch, "event", "other", 1), 400, invalid)
	checkpoints := root + "/checkpoints"
	check("GET", checkpoints+"?save=event", "", 200, `{"checkpoints":[]}`)
	if b.variant != "event" {
		t.Fatal(b.variant)
	}
	b.variant = ""
	cid := strings.Repeat("1", 23) + "-" + strings.Repeat("A", 26)
	check("DELETE", checkpoints+"/"+cid+"?save=event", "", 204, "")
	if b.variant != "event" || b.cid != cid {
		t.Fatal(b.variant)
	}
	for _, q := range []string{"save=", "save=event&save=event", "save=other", "save=%zz"} {
		check("GET", checkpoints+"?"+q, "", 400, invalid)
	}
	s, err = NewBrokered(c, map[string]string{"one": tv1}, new(fakeBroker))
	if err != nil {
		t.Fatal(err)
	}
	check("GET", list, "", 422, `{"error":"events_unavailable"}`)
}
