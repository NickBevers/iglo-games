package trial

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
)

func TestProfileRequiresBothContainersToStop(t *testing.T) {
	template := testRun(t)
	template.UID = uint32(os.Getuid())
	if template.UID == 0 {
		template.UID = 1000
	}
	makeLease := func(name string) (*Lease, error) {
		r := template
		r.RunDir = filepath.Join(filepath.Dir(template.RunDir), strings.Repeat(name, 32))
		if err := os.Mkdir(r.RunDir, 0700); err != nil {
			t.Fatal(err)
		}
		return NewLease("one", r)
	}
	l, err := NewLease("one", template)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if _, err := makeLease("1"); err != runner.ErrBusy {
		t.Fatal("overlapping lease")
	}
	if _, err := l.Prepare("one", "req", "roms/gb/Example game.gb"); err != nil {
		t.Fatal(err)
	}
	l.serving, l.claimed = true, true
	l.run.ContainerID = strings.Repeat("3", 64)
	l.Close()
	if _, err := makeLease("2"); err != runner.ErrBusy {
		t.Fatal("closed lease let another writer in")
	}
	sock := template.RunDir + "/inspect.sock"
	running := expectedDocker(l.run)
	wolf := expectedDocker(l.run)
	wolf.Name = "/iglo_wolf_" + filepath.Base(template.RunDir)
	wolf.Image = "sha256:" + strings.Repeat("4", 64)
	wolf.ID = strings.Repeat("5", 64)
	var stopped atomic.Int32
	srv := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		c, step := running, int32(2)
		switch q.URL.Path {
		case "/v1.45/containers/" + wolf.ID + "/json":
			c, step = wolf, 1
		case "/v1.45/containers/" + running.ID + "/json":
		default:
			w.WriteHeader(404)
			return
		}
		if stopped.Load() >= step {
			c.State.Running = new(bool)
			c.State.Pid = new(int)
			c.State.Status = "exited"
			c.State.FinishedAt = time.Now().Add(time.Second)
		}
		json.NewEncoder(w).Encode(c)
	})}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	defer srv.Close()
	retire := func() error { return l.Retire(t.Context(), sock, wolf.ID, wolf.Image) }
	if retire() == nil {
		t.Fatal("live Wolf released")
	}
	stopped.Store(1)
	if retire() == nil {
		t.Fatal("live game released")
	}
	stopped.Store(2)
	if l.Retire(t.Context(), sock, wolf.ID, running.Image) == nil {
		t.Fatal("wrong Wolf image")
	}
	if err := retire(); err != nil {
		t.Fatal(err)
	}
	next, err := makeLease("6")
	if err != nil {
		t.Fatal(err)
	}
	next.Close()
	if retire() == nil {
		t.Fatal("old lease released next generation")
	}
	if _, err := makeLease("7"); err != runner.ErrBusy {
		t.Fatal("unconfirmed generation reused")
	}
}
