package trial

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
)

func TestReapBeforeRelease(t *testing.T) {
	dir := t.TempDir()
	gen := strings.Repeat("a", 32)
	l := &Lease{run: Run{RunDir: dir + "/" + gen, Profile: dir + "/saved", ContainerID: strings.Repeat("b", 64)}}
	if guardProfile(l.run) != nil {
		t.Fatal("guard")
	}
	marker := l.run.Profile + ".admission/" + gen
	fail := true
	l.Cleanup = func(id string) error {
		if _, err := os.Lstat(marker); err != nil || id != l.run.ContainerID {
			t.Fatal("guard not held")
		}
		if fail {
			return runner.ErrHost
		}
		return nil
	}
	if l.clear() == nil || l.retired {
		t.Fatal("cleared without cleanup")
	}
	fail = false
	if l.clear() != nil || !l.retired {
		t.Fatal("cleanup failed")
	}
	if _, err := os.Lstat(marker); !os.IsNotExist(err) {
		t.Fatal("guard retained")
	}
}

func TestSlowWolfStop(t *testing.T) {
	dir := t.TempDir()
	socket := dir + "/stop"
	unixServer(t, socket, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2100 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	})
	if !localRequest(t.Context(), socket, http.MethodPost, "/v1.45/containers/"+strings.Repeat("a", 64)+"/stop?t=10", nil) {
		t.Fatal("failed slow clean stop")
	}
}
