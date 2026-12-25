package tv

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NickBevers/iglo-games/internal/runner"
)

type fakeBroker struct {
	calls, cancels            int
	device, request, game, id string
	err                       error
	autoSave                  bool
}

func (b *fakeBroker) Prepare(ctx context.Context, device, requestID, gameID string, autoSave bool) (string, error) {
	b.calls++
	b.autoSave = autoSave
	b.device, b.request, b.game = device, requestID, gameID
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return b.id, b.err
}

func (b *fakeBroker) CancelContext(ctx context.Context, device, id string) error {
	b.cancels++
	if id != b.id || device != b.device {
		return runner.ErrHost
	}
	return b.err
}

func TestBrokeredTV(t *testing.T) {
	_, c, _ := fixture(t)
	b := &fakeBroker{id: strings.Repeat("A", 26)}
	for _, tokens := range []map[string]string{{"one": tv1, "two": tv1}, {"one / two": tv1}, {"one": "bad"}} {
		if _, err := NewBrokered(c, tokens, b); err == nil {
			t.Fatal("invalid credentials accepted")
		}
	}
	s, err := NewBrokered(c, map[string]string{"one": tv1}, b)
	if err != nil {
		t.Fatal(err)
	}
	game := c.games[0].ID // Game Boy exercises the full catalog path.
	body := fmt.Sprintf(`{"game_id":"%s","request_id":"r"}`, game)
	for _, tc := range []struct {
		token, body string
		status      int
	}{
		{tv2, body, 401}, {tv1, strings.Replace(body, game, "roms/gb/Pokémon.gb", 1), 404},
		{tv1, strings.Replace(body, "}", `,"device":"one"}`, 1), 400},
	} {
		if w := call(s, "POST", "/launches", tc.token, tc.body); w.Code != tc.status || b.calls != 0 {
			t.Fatal("invalid prepare forwarded", w.Body)
		}
	}
	w := call(s, "POST", "/launches", tv1, body)
	var out launch
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.App != "Iglo game session" || out.ID != b.id || b.calls != 1 || b.device != "one" || b.request != "r" || b.game != game {
		t.Fatal("wrong preparation", w.Body)
	}
	if w := call(s, "DELETE", "/launches/"+b.id, tv2, ""); w.Code != 401 || b.cancels != 0 {
		t.Fatal("unauthorized cancellation")
	}
	if w := call(s, "DELETE", "/launches/"+b.id, tv1, ""); w.Code != 204 || b.cancels != 1 {
		t.Fatal("expected cancellation")
	}
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{runner.ErrBusy, 409, "session_busy"}, {runner.ErrMissing, 404, "game_missing"},
		{runner.ErrCore, 422, "core_missing"}, {errors.New("private details"), 503, "host_offline"},
	} {
		b.err = tc.err
		w := call(s, "POST", "/launches", tv1, body)
		if w.Code != tc.status || strings.TrimSpace(w.Body.String()) != `{"error":"`+tc.code+`"}` {
			t.Fatal("wrong public error", w.Body)
		}
	}
	if w := call(s, "DELETE", "/launches/"+b.id, tv1, ""); w.Code != 503 || strings.Contains(w.Body.String(), "private") {
		t.Fatal("failed cancellation hidden or leaked", w.Body)
	}
	b.err = nil
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r := httptest.NewRequestWithContext(ctx, "POST", base+"/launches", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+tv1)
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 503 {
		t.Fatal("canceled request admitted")
	}
}

func TestBrokeredTVOptIn(t *testing.T) {
	_, c, _ := fixture(t)
	b := &fakeBroker{id: strings.Repeat("A", 26)}
	s, err := NewBrokered(c, map[string]string{"one": tv1}, b)
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"game_id":"%s","request_id":"r","auto_save":true}`, c.games[0].ID)
	w := call(s, "POST", "/launches", tv1, body)
	if w.Code != 200 || b.calls != 1 || !b.autoSave {
		t.Fatal("opt-in did not reach broker", w.Body)
	}
}

func TestBrokeredDeviceLimits(t *testing.T) {
	_, c, _ := fixture(t)
	b := &fakeBroker{id: strings.Repeat("A", 26)}
	tokens := map[string]string{}
	if _, err := NewBrokered(c, tokens, b); err == nil {
		t.Fatal("accepted no devices")
	}
	for _, name := range []string{"tv", "phone", "A._~-0", strings.Repeat("z", 128)} {
		tokens[name] = rand.Text() + rand.Text()
		if _, err := NewBrokered(c, tokens, b); err != nil {
			t.Fatal(err)
		}
	}
	tokens["five"] = rand.Text() + rand.Text()
	if _, err := NewBrokered(c, tokens, b); err == nil {
		t.Fatal("accepted five devices")
	}
}

func TestPhoneGetsBusyDuringTVGame(t *testing.T) {
	_, c, _ := fixture(t)
	b := &fakeBroker{id: strings.Repeat("A", 26)}
	tokens := map[string]string{"tv": rand.Text() + rand.Text(), "phone": rand.Text() + rand.Text()}
	s, err := NewBrokered(c, tokens, b)
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"game_id":"%s","request_id":"r"}`, c.games[0].ID)
	if w := call(s, "POST", "/launches", tokens["tv"], body); w.Code != 200 || b.device != "tv" {
		t.Fatal("TV launch failed")
	}
	b.err = runner.ErrBusy
	w := call(s, "POST", "/launches", tokens["phone"], body)
	if b.device != "phone" || w.Code != 409 || strings.TrimSpace(w.Body.String()) != `{"error":"session_busy"}` {
		t.Fatal("phone did not receive busy")
	}
}

func TestGameCubeCheckpointNeverReachesBroker(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "roms/gc/Cube.rvz")
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	c, err := Scan(root)
	if err != nil || len(c.games) != 1 {
		t.Fatal("no GameCube game", err)
	}
	b := &fakeBroker{id: strings.Repeat("A", 26)}
	s, err := NewBrokered(c, map[string]string{"phone": tv1}, b)
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"game_id":"%s","request_id":"r","auto_save":true}`, c.games[0].ID)
	w := call(s, "POST", "/launches", tv1, body)
	if w.Code == 200 || b.calls != 0 || !strings.Contains(w.Body.String(), "unsupported_console") {
		t.Fatal("GameCube checkpoint reached the broker", w.Code, w.Body)
	}
	body = fmt.Sprintf(`{"game_id":"%s","request_id":"r2"}`, c.games[0].ID)
	if w := call(s, "POST", "/launches", tv1, body); w.Code != 200 || b.calls != 1 {
		t.Fatal("plain GameCube launch failed", w.Code, w.Body)
	}
}
