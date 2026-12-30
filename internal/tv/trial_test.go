package tv

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/trial"
)

func TestTrialBindsOneCatalogSelectionToOneDevice(t *testing.T) {
	normal, c, dir := fixture(t)
	root, err := os.MkdirTemp("/tmp", "tv-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	generation := root + "/" + strings.Repeat("a", 32)
	if err := os.Mkdir(generation, 0700); err != nil {
		t.Fatal(err)
	}
	uid := uint32(os.Getuid())
	if uid == 0 {
		uid = 1000
	}
	lease, err := trial.NewLease("one", trial.Run{ClientID: 42, UID: uid, Profile: root + "/profile", RunDir: generation, ImageID: "sha256:" + strings.Repeat("1", 64), Library: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	if _, err := NewTrial(c, map[string]string{"two": tv2}, lease); err == nil {
		t.Fatal("wrong TV admitted")
	}
	server, err := NewTrial(c, map[string]string{"one": tv1}, lease)
	if err != nil {
		t.Fatal(err)
	}
	post := func(s *Service, id string, code int) launch {
		w := call(s, "POST", "/launches", tv1, fmt.Sprintf(`{"game_id":"%s","request_id":"r"}`, id))
		if w.Code != code {
			t.Fatalf("expected %d, got %d: %s", code, w.Code, w.Body)
		}
		var got launch
		if code == 200 {
			if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.ID == "" || got.App != "Iglo game session" || strings.Contains(w.Body.String(), "roms/") {
				t.Fatal("invalid reply")
			}
		}
		return got
	}
	gb, gba := c.games[0].ID, c.games[1].ID
	post(normal, gba, 503)
	post(server, "roms/gb/Example.gb", 404)
	prepared := post(server, gb, 200)
	if post(server, gb, 200) != prepared {
		t.Fatal("reservation changed")
	}
	post(server, gba, 409)
	id, deadline, err := lease.Wait(t.Context())
	if err != nil || prepared.ID != id || time.Until(deadline) <= 0 || time.Until(deadline) > 30*time.Second {
		t.Fatal("missing host reservation")
	}
	if got := call(server, "DELETE", "/launches/"+prepared.ID, tv2, ""); got.Code != 401 {
		t.Fatal("wrong TV accepted")
	}
	post(server, gb, 200)
	if got := call(server, "DELETE", "/launches/"+prepared.ID, tv1, ""); got.Code != 204 {
		t.Fatal("cancel failed")
	}
	if _, _, err := lease.Wait(t.Context()); err == nil {
		t.Fatal("cancelled claim returned")
	}
	post(server, gb, 409)
}
