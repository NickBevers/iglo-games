package trial

import (
	"context"
	"encoding/json"
	"fmt"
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

func unixServer(t *testing.T, path string, h http.HandlerFunc) {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := http.Server{Handler: h}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
}

func TestWolfGeneration(t *testing.T) {
	for _, scenario := range []string{"release", "direct cancel ready", "normal", "other client", "other app", "stale session", "duplicate runner", "wrong session", "stale Wolf", "lost runner", "failed stop", "cancel before readiness", "cancel ready", "expired ready", "late runner", "session on cancel"} {
		t.Run(scenario, func(t *testing.T) {
			r := testRun(t)
			r.UID = uint32(os.Getuid())
			if r.UID == 0 {
				r.UID = 1000
			}
			r.Profile = filepath.Join(filepath.Dir(r.RunDir), "tv1", "Iglo game session")
			for _, d := range []string{r.Profile, r.RunDir + "/wolf"} {
				if err := os.MkdirAll(d, 0700); err != nil {
					t.Fatal(err)
				}
			}
			l, err := NewManagedLease("tv1", r)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			id, err := l.Prepare("tv1", "request", "roms/gb/Example game.gb")
			if err != nil {
				t.Fatal(err)
			}
			r = l.run
			r.ContainerID = strings.Repeat("5", 64)
			w := Wolf{DockerSocket: r.RunDir + "/docker.sock", ContainerID: strings.Repeat("8", 64), ImageID: "sha256:" + strings.Repeat("9", 64)}
			var started, launched, ended, stopped atomic.Bool
			wolfHandler := func(resp http.ResponseWriter, q *http.Request) {
				if q.Method != http.MethodGet {
					t.Error("unexpected Wolf mutation")
				}
				switch q.URL.Path {
				case "/api/v1/clients":
					client := r.client()
					if scenario == "other client" {
						client = "100"
					}
					fmt.Fprintf(resp, `{"success":true,"clients":[{"client_id":%q,"app_state_folder":"tv1"}]}`, client)
				case "/api/v1/apps":
					name := r.prefix()
					if scenario == "other app" {
						name = "other"
					}
					fmt.Fprintf(resp, `{"success":true,"apps":[{"id":"42","title":"Iglo game session","runner":{"type":"docker","name":%q,"image":%q}}]}`, name, esdeImage)
				case "/api/v1/sessions":
					if scenario == "stale session" || scenario == "session on cancel" && ended.Load() || launched.Load() && !ended.Load() {
						app := "42"
						if scenario == "wrong session" {
							app = "10"
						}
						fmt.Fprintf(resp, `{"success":true,"sessions":[{"app_id":%q,"client_id":%q}]}`, app, r.client())
					} else {
						fmt.Fprint(resp, `{"success":true,"sessions":[]}`)
					}
				default:
					t.Error("unknown Wolf API")
				}
			}
			unixServer(t, w.DockerSocket, func(resp http.ResponseWriter, q *http.Request) {
				switch q.Method + " " + q.URL.Path {
				case "GET /v1.45/containers/json":
					if q.URL.Query().Get("all") != "1" || !strings.Contains(q.URL.Query().Get("filters"), r.prefix()) {
						t.Error("bad filter")
					}
					if !launched.Load() && !(scenario == "late runner" && stopped.Load()) {
						fmt.Fprint(resp, "[]")
						return
					}
					entry := fmt.Sprintf(`{"Id":%q,"Names":[%q]}`, r.ContainerID, "/"+r.prefix()+"_"+r.client())
					if scenario == "duplicate runner" {
						entry += "," + entry
					}
					fmt.Fprintf(resp, "[%s]", entry)
				case "POST /v1.45/containers/" + w.ContainerID + "/start":
					if started.Swap(true) {
						t.Error("retried start")
					}
					unixServer(t, r.wolfSocket(), wolfHandler)
					resp.WriteHeader(204)
				case "POST /v1.45/containers/" + w.ContainerID + "/stop":
					if !ended.Load() {
						t.Error("stopped live game")
					}
					if scenario == "failed stop" {
						resp.WriteHeader(500)
						return
					}
					stopped.Store(true)
					resp.WriteHeader(204)
				case "GET /v1.45/containers/" + w.ContainerID + "/json", "GET /v1.45/containers/" + r.ContainerID + "/json":
					c := expectedDocker(r)
					done := ended.Load()
					if strings.Contains(q.URL.Path, w.ContainerID) {
						c.Image = w.ImageID
						c.ID = w.ContainerID
						c.Name = "/iglo_wolf_" + filepath.Base(r.RunDir)
						c.HostConfig.RestartPolicy.Name = "no"
						c.Mounts = c.Mounts[:1]
						c.Mounts[0].Source = r.RunDir + "/wolf"
						c.Mounts[0].Destination = "/var/run/wolf"
						*c.Mounts[0].RW = true
						if !started.Load() && scenario != "stale Wolf" {
							c.State.Status = "created"
							c.State.StartedAt = time.Time{}
							*c.State.Pid = 0
							*c.State.Running = false
						}
						done = stopped.Load()
					} else if scenario == "lost runner" && done {
						resp.WriteHeader(404)
						return
					}
					if done {
						c.State.Status = "exited"
						*c.State.Pid = 0
						*c.State.Running = false
						c.State.FinishedAt = time.Now().Add(time.Second)
					}
					json.NewEncoder(resp).Encode(c)
				default:
					t.Errorf("unexpected Docker request %s", q.URL.Path)
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			if scenario == "cancel before readiness" {
				l.Cancel("tv1", id)
				if w.Supervise(ctx, l) == nil || started.Load() || l.Ready(ctx, id) {
					t.Fatal("cancelled host started")
				}
				return
			}
			if scenario == "direct cancel ready" {
				l.Release = func(context.Context, string, runner.Game) error { t.Error("idle release signalled game"); return nil }
			}
			switch scenario {
			case "direct cancel ready", "cancel ready", "expired ready", "late runner", "session on cancel":
				if scenario == "expired ready" {
					l.run.Expires = time.Now().Add(300 * time.Millisecond)
				}
				result := make(chan error, 1)
				go func() { result <- w.Supervise(ctx, l) }()
				if !l.Ready(ctx, id) {
					t.Fatal("not ready")
				}
				ended.Store(true)
				if scenario != "expired ready" {
					l.Cancel("tv1", id)
				}
				err := <-result
				if scenario == "late runner" || scenario == "session on cancel" {
					if err == nil || l.retired || scenario == "session on cancel" && stopped.Load() {
						t.Fatal("unconfirmed idle teardown")
					}
				} else if err != nil || !l.retired || !stopped.Load() {
					t.Fatal("idle admission not retired")
				}
				return
			}
			app := w.start(ctx, r)
			switch scenario {
			case "other client", "other app", "stale session", "stale Wolf":
				if app != "" {
					t.Fatal("invalid Wolf accepted")
				}
				return
			}
			if app != "42" {
				t.Fatal("expected ready host")
			}
			launched.Store(true)
			e, err := w.creation(ctx, r, app, l)
			if scenario == "wrong session" || scenario == "duplicate runner" {
				if err == nil {
					t.Fatal("wrong client or duplicate runner accepted")
				}
				return
			}
			if err != nil || e.ContainerID != r.ContainerID {
				t.Fatal("missing creation")
			}
			// The Linux Docker test exercises the peer and claim. Model an already
			// consumed selection here to test teardown independently.
			l.run.ContainerID = r.ContainerID
			l.serving, l.claimed = true, true
			l.Close()
			if scenario == "release" {
				l.admitted = true
				l.Release = func(ctx context.Context, id string, game runner.Game) error {
					if id != r.ContainerID || game != "roms/gb/Example game.gb" || ctx.Err() != nil || ended.Swap(true) {
						t.Error("wrong release target")
					}
					return nil
				}
				l.Cancel("tv2", id)
				l.Cancel("tv1", "stale")
				if l.releaseRequested() {
					t.Fatal("unrelated release accepted")
				}
				l.Cancel("tv1", id)
				l.Cancel("tv1", id)
				if !l.releaseRequested() {
					t.Fatal("valid release lost")
				}
			} else {
				ended.Store(true)
			}
			err = w.finish(ctx, l, r, app)
			if scenario == "normal" || scenario == "release" {
				if err != nil || !l.retired || !stopped.Load() {
					t.Fatal("incomplete teardown")
				}
			} else if err != runner.ErrHost || l.retired || stopped.Load() {
				t.Fatal("uncertain teardown accepted")
			}
		})
	}
}

func TestReleaseGrace(t *testing.T) {
	for game, want := range map[runner.Game]time.Duration{
		"roms/3ds/Fog Flower.3DS": 90 * time.Second,
		"roms/nds/Fog Flower.nds": 20 * time.Second,
	} {
		l := &Lease{game: game, Release: func(context.Context, string, runner.Game) error { return nil }}
		if got := l.signal(t.Context(), "runner"); got != want {
			t.Error(game, got, want)
		}
	}
}
