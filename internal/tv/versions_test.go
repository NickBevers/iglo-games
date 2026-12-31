package tv

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/broker"
)

type versionClient struct {
	fakeBroker
	data broker.Versions
}

func (b *versionClient) Versions(_ context.Context, device string, ids []string) (broker.Versions, error) {
	b.device = device
	return b.data, b.err
}

func (b *versionClient) Choose(_ context.Context, device string, ids []string, forget bool) error {
	b.device = device
	b.data.Chosen = ids[0]
	if forget {
		b.data.Chosen = ""
	}
	return b.err
}

func TestVersionStart(t *testing.T) {
	c, err := Scan(libraryRoot(t, "Sky Pebble (USA).gba", "Sky Pebble (Europe).gba"))
	if err != nil {
		t.Fatal(err)
	}
	us, eu := opaque("gba/Sky Pebble (USA).gba"), opaque("gba/Sky Pebble (Europe).gba")
	b := &versionClient{}
	b.id = strings.Repeat("A", 26)
	s, err := NewBrokered(c, map[string]string{"one": tv1}, b)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "/games/" + eu + "/version"
	check := func(s *Service, start, saves, chosen string) {
		t.Helper()
		w := call(s, "GET", endpoint+"s?", tv1, "")
		var result struct {
			Start, Saves string
			Versions     []versionGame
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Start != start || result.Saves != saves || len(result.Versions) != 2 || result.Versions[0].ID != us || !result.Versions[0].Default {
			t.Fatal(w.Body)
		}
		for i, v := range result.Versions {
			if v.Chosen != (chosen == v.ID) || saves == "known" && (v.Save != b.data.Times[i].Save || v.Event != b.data.Times[i].Event || v.Checkpoint != b.data.Times[i].Checkpoint) {
				t.Fatal(w.Body)
			}
		}
		if strings.Contains(w.Body.String(), "0001-") || strings.Contains(w.Body.String(), `"chosen":false`) || saves == "unknown" && strings.Contains(w.Body.String(), `_at"`) {
			t.Fatal(w.Body)
		}
	}
	legacy, err := NewBrokered(c, map[string]string{"one": tv1}, &fakeBroker{})
	if err != nil {
		t.Fatal(err)
	}
	check(legacy, us, "unknown", "")
	b.err = errors.ErrUnsupported
	check(s, us, "unknown", "")
	b.err = nil
	now := time.Unix(123, 456).UTC()
	b.data.Times = make([]broker.SaveTimes, 2)
	check(s, us, "known", "")
	for _, times := range []broker.SaveTimes{{Save: now}, {Event: now}, {Checkpoint: now, Manual: now}, {Checkpoint: now, Auto: now}} {
		b.data.Times[1] = times
		check(s, eu, "known", "")
	}
	b.data.Times[0].Save = now.Add(-time.Hour)
	check(s, us, "known", "")
	b.data.Times[1].Manual = now.Add(-time.Minute)
	check(s, eu, "known", "")
	b.data.Times[0].Save = now.Add(-time.Minute)
	check(s, us, "known", "")
	b.data.Times[0].Save = now.Add(time.Hour)
	for _, method := range []string{"PUT", "DELETE"} {
		if call(s, method, endpoint, tv1, "{}").Code != 400 || call(s, method, endpoint+"?device=x", tv1, "").Code != 400 || call(s, method, endpoint, tv2, "").Code != 401 {
			t.Fatal(method)
		}
	}
	if call(s, "PUT", endpoint, tv1, "").Code != 204 || b.device != "one" {
		t.Fatal("choice")
	}
	check(s, eu, "known", eu)
	b.data.Times = nil
	check(s, eu, "unknown", eu)
	if w := call(s, "POST", "/launches", tv1, `{"game_id":"`+us+`","request_id":"r"}`); w.Code != 200 || b.game != us {
		t.Fatal(w.Body)
	}
	if call(s, "DELETE", "/games/"+us+"/version", tv1, "").Code != 204 {
		t.Fatal("forget")
	}
	check(s, us, "unknown", "")
}
