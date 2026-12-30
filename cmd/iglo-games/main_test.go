package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/NickBevers/iglo-games/internal/tv"
)

func TestCatalogDefaultsToOfflineLaunches(t *testing.T) {
	dir := t.TempDir()
	if os.MkdirAll(dir+"/roms/gba", 0700) != nil || os.WriteFile(dir+"/roms/gba/test.gba", nil, 0600) != nil {
		t.Fatal("fixture")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	c, err := tv.Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("a", 32)
	tokens := map[string]string{"one": token}
	if _, err := service(c, tokens, "relative.sock"); err == nil {
		t.Fatal("invalid lab configuration accepted")
	}
	s, err := service(c, tokens, "")
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, data string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/gaming/tv/v1/"+path, strings.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	list := call("GET", "games", "")
	var games struct{ Games []struct{ ID string } }
	if list.Code != 200 || json.Unmarshal(list.Body.Bytes(), &games) != nil || len(games.Games) != 1 {
		t.Fatal("missing game")
	}
	w := call("POST", "launches", `{"game_id":"`+games.Games[0].ID+`","request_id":"first"}`)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "host_offline") {
		t.Fatal("launch enabled without explicit lab setting")
	}
}
