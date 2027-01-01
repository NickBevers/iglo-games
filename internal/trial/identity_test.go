package trial

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
)

func testRun(t *testing.T) Run {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "iglo-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	r := Run{ClientID: 12345, UID: 1000, RunDir: dir + "/" + strings.Repeat("b", 32), Profile: dir + "/profile", Library: dir + "/library", ImageID: "sha256:" + strings.Repeat("c", 64)}
	for _, d := range []string{r.RunDir, r.Profile, r.Library + "/roms/gb"} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(r.Library+"/roms/gb/Example game.gb", []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	return r
}

func expectedDocker(r Run) inspection {
	c := inspection{ID: r.ContainerID, Name: "/iglo_gba_" + filepath.Base(r.RunDir) + "_12345", Image: r.ImageID, Created: r.Prepared.Add(time.Millisecond), RestartCount: new(int)}
	c.HostConfig.NetworkMode = "none"
	c.HostConfig.Privileged = new(bool)
	c.State.StartedAt = c.Created.Add(time.Millisecond)
	c.State.Status = "running"
	running, pid := true, 55
	c.State.Running = &running
	c.State.Pid = &pid
	c.State.Paused, c.State.Restarting, c.State.Dead = new(bool), new(bool), new(bool)
	for src, dst := range map[string]string{
		r.RunDir + "/claim":          "/run/iglo-claim",
		r.RunDir + "/iglo-games-gba": "/opt/iglo/iglo-games-gba",
		r.RunDir + "/run-gba":        "/opt/iglo/run-gba",
		r.RunDir + "/startup-app.sh": "/opt/gow/startup-app.sh",
		r.Library + "/roms":          "/library/roms",
		r.Profile:                    "/home/retro",
	} {
		rw := dst == "/home/retro"
		c.Mounts = append(c.Mounts, struct {
			Source, Destination, Type string
			RW                        *bool
		}{src, dst, "bind", &rw})
	}
	return c
}

func TestInspection(t *testing.T) {
	r := testRun(t)
	r.Prepared = time.Now().Add(-time.Second)
	r.Expires = r.Prepared.Add(30 * time.Second)
	r.ContainerID = strings.Repeat("d", 64)
	sock := r.RunDir + "/docker.sock"
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var response atomic.Pointer[inspection]
	srv := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method != http.MethodGet || q.URL.RequestURI() != "/v1.45/containers/"+r.ContainerID+"/json" {
			t.Error("unexpected Docker request")
			w.WriteHeader(403)
			return
		}
		c := response.Load()
		if c == nil {
			w.WriteHeader(404)
			return
		}
		json.NewEncoder(w).Encode(c)
	})}
	go srv.Serve(ln)
	defer srv.Close()
	ctx := t.Context()
	if r.running(ctx, sock) || r.Exited(ctx, sock) {
		t.Fatal("missing container accepted")
	}
	c := expectedDocker(r)
	response.Store(&c)
	if !r.running(ctx, sock) || r.Exited(ctx, sock) {
		t.Fatal("live runner misidentified")
	}
	for _, caps := range [][2]string{{"CAP_NET_ADMIN", "CAP_NET_RAW"}, {"net_admin", "NET_RAW"}, {"cap_net_admin", "all"}} {
		c = expectedDocker(r)
		c.HostConfig.CapAdd, c.HostConfig.CapDrop = []string{caps[0]}, []string{caps[1]}
		response.Store(&c)
		if !r.running(ctx, sock) {
			t.Fatal("input capability rejected", caps)
		}
	}
	for name, change := range map[string]func(*inspection){
		"wrong id":      func(c *inspection) { c.ID = strings.Repeat("f", 64) },
		"wrong client":  func(c *inspection) { c.Name += "1" },
		"other image":   func(c *inspection) { c.Image = "other" },
		"old":           func(c *inspection) { c.Created = r.Prepared },
		"late":          func(c *inspection) { c.State.StartedAt = r.Expires },
		"restart":       func(c *inspection) { *c.RestartCount = 1 },
		"paused":        func(c *inspection) { *c.State.Paused = true },
		"privileged":    func(c *inspection) { *c.HostConfig.Privileged = true },
		"missing field": func(c *inspection) { c.HostConfig.Privileged = nil },
		"two caps": func(c *inspection) {
			c.HostConfig.CapAdd, c.HostConfig.CapDrop = []string{"NET_ADMIN", "SYS_ADMIN"}, []string{"NET_RAW"}
		},
		"other cap": func(c *inspection) {
			c.HostConfig.CapAdd, c.HostConfig.CapDrop = []string{"SYS_ADMIN"}, []string{"NET_RAW"}
		},
		"every cap": func(c *inspection) {
			c.HostConfig.CapAdd, c.HostConfig.CapDrop = []string{"ALL"}, []string{"NET_RAW"}
		},
		"no raw drop": func(c *inspection) { c.HostConfig.CapAdd = []string{"NET_ADMIN"} },
		"network":     func(c *inspection) { c.HostConfig.NetworkMode = "host" },
		"wrong profile": func(c *inspection) {
			for i, m := range c.Mounts {
				if m.Destination == "/home/retro" {
					c.Mounts[i].Source = "/other"
				}
			}
		},
		"writable claim": func(c *inspection) {
			for i, m := range c.Mounts {
				if m.Destination == "/run/iglo-claim" {
					*c.Mounts[i].RW = true
				}
			}
		},
		"duplicate":    func(c *inspection) { c.Mounts = append(c.Mounts, c.Mounts[0]) },
		"missing bind": func(c *inspection) { c.Mounts = c.Mounts[1:] },
	} {
		t.Run(name, func(t *testing.T) {
			c := expectedDocker(r)
			change(&c)
			response.Store(&c)
			if r.running(ctx, sock) || r.Exited(ctx, sock) {
				t.Fatal("invalid container accepted")
			}
		})
	}
	ended := expectedDocker(r)
	ended.State.Status = "exited"
	ended.State.FinishedAt = time.Now()
	*ended.State.Running = false
	*ended.State.Pid = 0
	response.Store(&ended)
	if r.running(ctx, sock) || !r.Exited(ctx, sock) {
		t.Fatal("confirmed exit rejected")
	}
}

func TestLease(t *testing.T) {
	const selection runner.Game = "roms/gb/Example game.gb"
	for _, tc := range []string{"wrong generation", "wrong client", "expired", "cancel", "concurrent claims", "file removed", "untrusted peer"} {
		t.Run(tc, func(t *testing.T) {
			r := testRun(t)
			r.UID = uint32(os.Getuid())
			if r.UID == 0 {
				r.UID = 1000
			}
			l, err := NewLease("tv", r)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			now := time.Now()
			l.now = func() time.Time { return now }
			if _, err := l.Prepare("other", "first", selection); err == nil {
				t.Fatal("wrong TV")
			}
			id, err := l.Prepare("tv", "first", selection)
			if err != nil {
				t.Fatal(err)
			}
			if retry, err := l.Prepare("tv", "first", selection); retry != id || err != nil {
				t.Fatal("retry changed")
			}
			if _, err := l.Prepare("tv", "another", selection); err != runner.ErrBusy {
				t.Fatal("second admission")
			}
			l.Cancel("other", id)
			ev := Created{filepath.Base(r.RunDir), strings.Repeat("e", 64), r.ClientID}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			switch tc {
			case "wrong generation":
				ev.Generation = "another"
			case "wrong client":
				ev.ClientID++
			case "untrusted peer":
				if os.Getuid() == 0 {
					t.Skip("requires nonroot socket owner")
				}
				go func() { ReceiveGame(ctx, r.RunDir+"/claim/launch.sock", r.Library) }()
			default:
				l.serving = true
				if tc == "expired" {
					now = now.Add(30 * time.Second)
				}
				if tc == "cancel" {
					l.Cancel("tv", id)
				}
				if tc == "file removed" {
					if err := os.Remove(r.Library + "/" + string(selection)); err != nil {
						t.Fatal(err)
					}
				}
				var wg sync.WaitGroup
				var claims atomic.Int32
				for range 24 {
					wg.Go(func() {
						if got, ok := l.consume(ctx); ok && got == selection {
							claims.Add(1)
						}
					})
				}
				wg.Wait()
				expected := int32(0)
				if tc == "concurrent claims" {
					expected = 1
					l.Cancel("tv", id)
					if !l.claimed {
						t.Fatal("revoked active claim")
					}
				}
				if claims.Load() != expected {
					t.Fatalf("got %d claims", claims.Load())
				}
				l.Close()
			}
			if err := l.Serve(ctx, id, ev, r.RunDir+"/absent"); err == nil {
				t.Fatal("invalid attempt served")
			}
			if _, err := l.Prepare("tv", "first", selection); err == nil {
				t.Fatal("reused generation")
			}
			if l.RunnerExited(ctx, r.RunDir+"/absent") {
				t.Fatal("inspection failure treated as exit")
			}
		})
	}
}

func TestFDSInspection(t *testing.T) {
	r := testRun(t)
	r.Prepared = time.Now().Add(-time.Second)
	r.Expires = r.Prepared.Add(30 * time.Second)
	r.ContainerID = strings.Repeat("d", 64)
	bind := r.FDSBind()
	r.Runtime = []Bind{bind}
	c := expectedDocker(r)
	if r.matches(c) {
		t.Fatal("missing BIOS bind")
	}
	m := c.Mounts[0]
	m.Source, m.Destination, m.RW = bind.Source, bind.Destination, new(bool)
	c.Mounts = append(c.Mounts, m)
	if !r.matches(c) {
		t.Fatal("read only BIOS bind")
	}
	*m.RW = true
	if r.matches(c) {
		t.Fatal("writable BIOS bind")
	}
}

func TestAzaharLease(t *testing.T) {
	r := testRun(t)
	const rom runner.Game = "roms/3ds/Fog Flower.3ds"
	for _, dir := range []string{r.Library + "/roms/3ds", r.RunDir + "/cores"} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{r.Library + "/" + string(rom), r.RunDir + "/cores/" + runner.AzaharCore} {
		if err := os.WriteFile(file, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	l := &Lease{device: "one", run: r, now: time.Now, ready: make(chan struct{})}
	for _, variant := range []string{"event", "checkpoint", "auto"} {
		l.Save, l.Checkpoint, l.run.AutoSave = "", "", variant == "auto"
		if variant == "event" {
			l.Save = "event"
		}
		if variant == "checkpoint" {
			l.Checkpoint = "old"
		}
		if id, err := l.Prepare("one", "req", rom); err != ErrUnavailable || id != "" || l.id != "" {
			t.Fatal(variant, id, err)
		}
	}
	l.run.AutoSave = false
	if id, err := l.Prepare("one", "req", rom); err != nil || id == "" {
		t.Fatal(id, err)
	}
}
