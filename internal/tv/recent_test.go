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
	recent []string
	owner  string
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
