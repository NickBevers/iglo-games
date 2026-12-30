package tv

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

type historyBroker struct {
	fakeBroker
	recent               []string
	owner, removed, save string
}

func (h *historyBroker) Recent(ctx context.Context, device string) ([]string, error) {
	h.owner = device
	return h.recent, h.err
}

func TestRecentAuthenticatedCurrentCatalog(t *testing.T) {
	normal, c, dir := fixture(t)
	if w := call(normal, "GET", "/recent", tv1, ""); w.Code != 404 {
		t.Fatal("default recent route enabled")
	}
	h := &historyBroker{}
	s, err := NewBrokered(c, map[string]string{"one": tv1}, h)
	if err != nil {
		t.Fatal(err)
	}
	if w := call(s, "GET", "/recent", tv2, ""); w.Code != 401 || h.owner != "" {
		t.Fatal("unauthorized history read")
	}
	if w := call(s, "GET", "/recent?device=other", tv1, ""); w.Code != 200 || h.owner != "one" || strings.TrimSpace(w.Body.String()) != `{"games":[]}` {
		t.Fatal("empty list or ownership", w.Body)
	}
	first, second := c.games[1].ID, c.games[0].ID
	h.recent = []string{first, first, opaque("missing"), "roms/private", second}
	w := call(s, "GET", "/recent", tv1, "")
	var result page
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Games) != 2 || result.Games[0].ID != first || !result.Games[0].HasCover || result.Games[1].ID != second || strings.Contains(w.Body.String(), "roms/") {
		t.Fatal("incorrect recent list", w.Body)
	}
	if err := os.Remove(dir + "/" + c.byID[first].rom); err != nil {
		t.Fatal(err)
	}
	w = call(s, "GET", "/recent", tv1, "")
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Games) != 1 || result.Games[0].ID != second || h.calls != 0 {
		t.Fatal("unavailable game returned or prepared", w.Body)
	}
	h.err = errors.ErrUnsupported
	if w := call(s, "GET", "/recent", tv1, ""); w.Code != 404 {
		t.Fatal("old host compatibility")
	}
	h.err = errors.New("private details")
	if w := call(s, "GET", "/recent", tv1, ""); w.Code != 503 || strings.Contains(w.Body.String(), "private") {
		t.Fatal("host error leak")
	}
}

func (h *historyBroker) RemoveRecent(_ context.Context, device, id, save string) error {
	h.owner, h.removed, h.save = device, id, save
	return h.err
}

func TestRecentSavesAndRemoval(t *testing.T) {
	_, c, _ := fixture(t)
	id := c.games[0].ID
	h := &historyBroker{recent: []string{id + ":event", id, id + ":event"}}
	s, err := NewBrokered(c, map[string]string{"one": tv1}, h)
	if err != nil {
		t.Fatal(err)
	}
	w := call(s, "GET", "/recent", tv1, "")
	var result struct{ Games []recentGame }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Games) != 2 ||
		result.Games[0].ID != id || result.Games[0].Save != "event" || result.Games[1].ID != id || strings.Count(w.Body.String(), `"save"`) != 1 {
		t.Fatal(w.Body)
	}
	path := "/recent/" + id
	check := func(method, path, token, body string, status int, code string) {
		t.Helper()
		w := call(s, method, path, token, body)
		want := ""
		if code != "" {
			want = `{"error":"` + code + `"}`
		}
		if w.Code != status || strings.TrimSpace(w.Body.String()) != want {
			t.Fatal(path, w.Code, w.Body)
		}
	}
	check("GET", "/recent", tv1, "{}", 400, "invalid_request")
	check("DELETE", path, tv2, "", 401, "unauthorized")
	check("DELETE", "/recent/bad", tv1, "", 404, "game_missing")
	check("DELETE", path, tv1, "{}", 400, "invalid_request")
	for _, query := range []string{"save=", "save=main", "save=event&save=event", "save=event&x=1", "device=other"} {
		check("DELETE", path+"?"+query, tv1, "", 400, "invalid_request")
	}
	if h.removed != "" {
		t.Fatal("unexpected removal")
	}
	check("DELETE", path+"?save=event", tv1, "", 204, "")
	if h.owner != "one" || h.removed != id || h.save != "event" {
		t.Fatal("wrong event removal")
	}
	gone := opaque("gone")
	check("DELETE", "/recent/"+gone, tv1, "", 204, "")
	if h.removed != gone || h.save != "" {
		t.Fatal("wrong main removal")
	}
	h.err = errors.ErrUnsupported
	check("DELETE", path, tv1, "", 404, "unavailable")
	h.err = errors.New("private")
	check("DELETE", path, tv1, "", 503, "host_offline")
}
