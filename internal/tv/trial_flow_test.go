package tv

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/trial"
)

func TestTrialHandoffUsesThePreparedCatalogGame(t *testing.T) {
	service, catalog, library := fixture(t)
	reservations := &launches{now: time.Now}
	// The production HTTPS service leaves this unset until it has a trusted
	// Wolf adapter. Here the local socket receiver stands in for that runner.
	service.host = reservations

	response := call(service, "GET", "/games?system=gba&q=mon", tv1, "")
	var matches struct {
		Games []struct {
			ID string `json:"id"`
		} `json:"games"`
	}
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &matches) != nil || len(matches.Games) != 1 {
		t.Fatalf("search result = %d %s", response.Code, response.Body)
	}
	request, err := json.Marshal(map[string]string{"game_id": matches.Games[0].ID, "request_id": "trial-once"})
	if err != nil {
		t.Fatal(err)
	}
	response = call(service, "POST", "/launches", tv1, string(request))
	var prepared launch
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &prepared) != nil || prepared.ID == "" {
		t.Fatalf("launch response = %d %s", response.Code, response.Body)
	}

	runDir, err := os.MkdirTemp("/tmp", "iglo-claim-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(runDir) })
	listener, err := trial.Listen(runDir, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		finished <- listener.Serve(ctx, library, func(context.Context, *net.UnixConn) bool {
			return true // The production adapter must attest a fresh Wolf runner.
		}, func() (runner.GBA, bool) {
			selected, ok := reservations.claim("one", prepared.ID, catalog)
			return runner.GBA(selected.rom), ok
		})
	}()
	selected, err := trial.Receive(ctx, filepath.Join(runDir, "claim", "launch.sock"), library)
	if err != nil || selected != "roms/gba/Pokémon (USA).gba" {
		t.Fatalf("selected = %q, err = %v", selected, err)
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if _, err := trial.Receive(ctx, filepath.Join(runDir, "claim", "launch.sock"), library); err == nil {
		t.Fatal("second runner claimed the same launch")
	}
	if got := call(service, "DELETE", "/launches/"+prepared.ID, tv1, ""); got.Code != 204 {
		t.Fatalf("cancel returned %d", got.Code)
	}
	if _, code := reservations.prepare(t.Context(), "two", requestForAnotherGame(matches.Games[0].ID)); code != "session_busy" {
		t.Fatalf("claimed game released before exit: %s", code)
	}
	reservations.finished(prepared.ID)
	if _, code := reservations.prepare(t.Context(), "two", requestForAnotherGame(matches.Games[0].ID)); code != "" {
		t.Fatalf("prepare after the previous run ended: %s", code)
	}
}

func requestForAnotherGame(id string) request {
	return request{Game: id, ID: "second-trial"}
}
