package trial

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
)

// Wolf facb8e0 api/endpoints.cpp and events/reflectors.hpp. Verified on
// the pinned image on 2026-12-21. Omit all stream secret fields.
type clientList struct {
	Success bool
	Clients []struct {
		ID     string `json:"client_id"`
		Folder string `json:"app_state_folder"`
	}
}
type appList struct {
	Success bool
	Apps    []struct {
		Title, ID string
		Runner    struct{ Type, Name, Image string }
	}
}
type sessionList struct {
	Success  bool
	Sessions []struct {
		Client string `json:"client_id"`
		App    string `json:"app_id"`
	}
}

const esdeImage = "ghcr.io/games-on-whales/es-de:edge@sha256:b718b0a0782a98c6f4a761bc43b2ac984d732f3e2f647ee4614c4986db6b194d"

// Wolf owns one precreated, never started lab container. Its socket bind
// and runner name must be unique to the reservation. Never pass a shared
// server or a production state tree.
type Wolf struct {
	DockerSocket, ContainerID, ImageID string
}

func (r Run) wolfSocket() string { return r.RunDir + "/wolf/wolf.sock" }
func (r Run) prefix() string     { return "iglo_gba_" + filepath.Base(r.RunDir) }
func (r Run) client() string     { return strconv.FormatUint(r.ClientID, 10) }

func (r Run) paired(clients clientList) bool {
	ids := r.PairedIDs
	if ids == nil {
		ids = []uint64{r.ClientID}
	}
	if !clients.Success || len(clients.Clients) != len(ids) {
		return false
	}
	expected := make(map[string]bool, len(ids))
	for _, id := range ids {
		expected[strconv.FormatUint(id, 10)] = true
	}
	if !expected[r.client()] {
		return false
	}
	folder := filepath.Base(filepath.Dir(r.Profile))
	for _, client := range clients.Clients {
		if !expected[client.ID] || client.Folder != folder {
			return false
		}
		delete(expected, client.ID)
	}
	return len(expected) == 0
}

func (r Run) wolfApp(ctx context.Context) string {
	var clients clientList
	var apps appList
	if !localRequest(ctx, r.wolfSocket(), http.MethodGet, "/api/v1/clients", &clients) ||
		!r.paired(clients) ||
		!localRequest(ctx, r.wolfSocket(), http.MethodGet, "/api/v1/apps", &apps) || !apps.Success || len(apps.Apps) != 1 {
		return ""
	}
	a := apps.Apps[0]
	if a.Title != "Iglo game session" || filepath.Base(r.Profile) != a.Title || a.Runner.Name != r.prefix() ||
		(a.Runner.Type != "docker" && a.Runner.Type != "Docker") || a.Runner.Image != esdeImage {
		return ""
	}
	return a.ID
}

func (r Run) sessions(ctx context.Context, app string) (int, bool) {
	var s sessionList
	if !localRequest(ctx, r.wolfSocket(), http.MethodGet, "/api/v1/sessions", &s) || !s.Success || s.Sessions == nil || len(s.Sessions) > 1 {
		return 0, false
	}
	if len(s.Sessions) == 1 && (s.Sessions[0].Client != r.client() || s.Sessions[0].App != app) {
		return 0, false
	}
	return len(s.Sessions), true
}

// Docker Engine 26.1.5 v1.45 ContainerList, ContainerStart, ContainerStop.
// Verified 2026-12-21. Include stopped runners to detect conflicting starts.
func (w Wolf) runner(ctx context.Context, r Run) (string, bool) {
	filters, _ := json.Marshal(map[string][]string{"name": {r.prefix() + "_"}})
	var list []struct {
		ID    string
		Names []string
	}
	if !localRequest(ctx, w.DockerSocket, http.MethodGet, "/v1.45/containers/json?all=1&filters="+url.QueryEscape(string(filters)), &list) || list == nil || len(list) > 1 {
		return "", false
	}
	if len(list) == 0 {
		return "", true
	}
	if len(list[0].Names) != 1 || list[0].Names[0] != "/"+r.prefix()+"_"+r.client() || !objectID.MatchString(list[0].ID) {
		return "", false
	}
	return list[0].ID, true
}

func (w Wolf) instance(ctx context.Context, r Run, status string) bool {
	c, ok := inspectContainer(ctx, w.DockerSocket, w.ContainerID)
	if !ok || !validImage(w.ImageID) || c.Image != w.ImageID || c.Name != "/iglo_wolf_"+filepath.Base(r.RunDir) ||
		c.RestartCount == nil || *c.RestartCount != 0 || c.HostConfig.RestartPolicy.Name != "no" ||
		c.HostConfig.Privileged == nil || *c.HostConfig.Privileged || c.State.Status != status ||
		c.State.Running == nil || c.State.Pid == nil || !c.State.FinishedAt.IsZero() {
		return false
	}
	socketBind := false
	for _, m := range c.Mounts {
		if m.Destination == "/var/run/wolf" {
			if socketBind || m.Source != r.RunDir+"/wolf" || m.Type != "bind" || m.RW == nil || !*m.RW {
				return false
			}
			socketBind = true
		}
	}
	if !socketBind {
		return false
	}
	if status == "created" {
		return !*c.State.Running && *c.State.Pid == 0 && c.State.StartedAt.IsZero()
	}
	return status == "running" && *c.State.Running && *c.State.Pid > 0 &&
		c.State.StartedAt.After(r.Prepared) && c.State.StartedAt.Before(r.Expires)
}

func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (w Wolf) start(ctx context.Context, r Run) string {
	if !w.instance(ctx, r, "created") {
		return ""
	}
	if id, ok := w.runner(ctx, r); !ok || id != "" {
		return ""
	}
	if _, err := os.Lstat(r.wolfSocket()); !os.IsNotExist(err) {
		return ""
	}
	if !localRequest(ctx, w.DockerSocket, http.MethodPost, "/v1.45/containers/"+w.ContainerID+"/start", nil) {
		return ""
	}
	for {
		info, err := os.Lstat(r.wolfSocket())
		if err == nil && info.Mode()&os.ModeSocket != 0 {
			break
		}
		if !os.IsNotExist(err) || !pause(ctx, 50*time.Millisecond) {
			return ""
		}
	}
	if !w.instance(ctx, r, "running") {
		return ""
	}
	app := r.wolfApp(ctx)
	if app == "" {
		return ""
	}
	if n, ok := r.sessions(ctx, app); !ok || n != 0 {
		return ""
	}
	return app
}

func (w Wolf) creation(ctx context.Context, r Run, app string, l *Lease) (Created, error) {
	for {
		id, ok := w.runner(ctx, r)
		if !ok {
			return Created{}, runner.ErrHost
		}
		if id == "" && l.releaseRequested() {
			n, ok := r.sessions(ctx, app)
			if !ok {
				return Created{}, runner.ErrHost
			}
			if n == 0 {
				return Created{}, context.Canceled
			}
		}
		if id != "" {
			n, ok := r.sessions(ctx, app)
			if !ok || n != 1 || r.wolfApp(ctx) != app || !w.instance(ctx, r, "running") {
				return Created{}, runner.ErrHost
			}
			r.ContainerID = id
			c, ok := inspectContainer(ctx, w.DockerSocket, id)
			if !ok {
				return Created{}, runner.ErrHost
			}
			if c.State.Status == "running" && r.matches(c) {
				return Created{filepath.Base(r.RunDir), id, r.ClientID}, nil
			}
			if c.State.Status != "created" {
				return Created{}, runner.ErrHost
			}
		}
		if !pause(ctx, 100*time.Millisecond) {
			return Created{}, runner.ErrHost
		}
	}
}

// Supervise releases a direct game only on a matching authenticated request.
// It never forces a live container to stop. Retain the guard on uncertainty.
func (w Wolf) Supervise(ctx context.Context, l *Lease) error {
	l.mu.Lock()
	if l.accept == nil || l.supervising || l.spent {
		l.mu.Unlock()
		return runner.ErrHost
	}
	l.supervising = true
	l.mu.Unlock()
	defer l.Close()
	id, deadline, err := l.Wait(ctx)
	if err != nil {
		return err
	}
	l.mu.Lock()
	r := l.run
	l.mu.Unlock()
	opening, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	app := w.start(opening, r)
	if app == "" {
		return runner.ErrHost
	}
	l.mu.Lock()
	if l.spent || l.admitted || l.accept == nil {
		l.mu.Unlock()
		return runner.ErrHost
	}
	l.cancel = cancel
	l.admitted = true
	close(l.accept)
	l.mu.Unlock()
	event, err := w.creation(opening, r, app, l)
	if err != nil {
		if (opening.Err() != nil || err == context.Canceled && l.releaseRequested()) && ctx.Err() == nil {
			l.Close()
			return w.finishIdle(ctx, l, r, app)
		}
		return err
	}
	if err = l.Serve(opening, id, event, w.DockerSocket); err != nil {
		return err
	}
	r.ContainerID = event.ContainerID
	if l.HandedOff != nil {
		l.HandedOff()
	}
	return w.finish(ctx, l, r, app)
}

func (w Wolf) finish(ctx context.Context, l *Lease, r Run, app string) error {
	var releaseDeadline time.Time
	for {
		c, ok := inspectContainer(ctx, w.DockerSocket, r.ContainerID)
		if !ok || !r.matches(c) {
			return runner.ErrHost
		}
		if c.stopped() {
			break
		}
		if !releaseDeadline.IsZero() && time.Now().After(releaseDeadline) {
			return runner.ErrHost
		}
		if releaseDeadline.IsZero() && l.releaseRequested() {
			if c.State.Status != "running" || !*c.State.Running || !w.instance(ctx, r, "running") || r.wolfApp(ctx) != app {
				return runner.ErrHost
			}
			id, unique := w.runner(ctx, r)
			if !unique || id != r.ContainerID {
				return runner.ErrHost
			}
			if _, ok := r.sessions(ctx, app); !ok {
				return runner.ErrHost
			}
			// Only one graceful signal. A timeout never authorizes a forced stop.
			signalCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := l.Release(signalCtx, r.ContainerID, l.game)
			cancel()
			// An ordinary game exit can race Docker exec. Give the app
			// wrapper time to finish even if no live process was found.
			releaseDeadline = time.Now().Add(20 * time.Second)
			if err != nil {
				releaseDeadline = time.Now().Add(8 * time.Second)
			}
		}
		if c.State.Status != "running" || !*c.State.Running || !pause(ctx, time.Second) {
			return runner.ErrHost
		}
	}
	cleanup, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	for {
		n, ok := r.sessions(cleanup, app)
		if !ok {
			return runner.ErrHost
		}
		if n == 0 {
			break
		}
		if !pause(cleanup, 100*time.Millisecond) {
			return runner.ErrHost
		}
	}
	if !w.instance(cleanup, r, "running") || !localRequest(cleanup, w.DockerSocket, http.MethodPost, "/v1.45/containers/"+w.ContainerID+"/stop?t=10", nil) {
		return runner.ErrHost
	}
	if got, ok := w.runner(cleanup, r); !ok || got != r.ContainerID {
		return runner.ErrHost
	}
	return l.Retire(cleanup, w.DockerSocket, w.ContainerID, w.ImageID)
}

// finishIdle applies only to a cancelled or expired admission. A session,
// a runner, or missing evidence at any point keeps the profile locked.
func (w Wolf) finishIdle(ctx context.Context, l *Lease, r Run, app string) error {
	cleanup, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.admitted || !l.spent || l.claimed || l.conflict || l.serving || l.retired ||
		l.run.ContainerID != "" || l.run.RunDir != r.RunDir || !w.instance(cleanup, r, "running") || r.wolfApp(cleanup) != app || app == "" {
		return runner.ErrHost
	}
	if n, ok := r.sessions(cleanup, app); !ok || n != 0 {
		return runner.ErrHost
	}
	if got, ok := w.runner(cleanup, r); !ok || got != "" {
		return runner.ErrHost
	}
	if !localRequest(cleanup, w.DockerSocket, http.MethodPost, "/v1.45/containers/"+w.ContainerID+"/stop?t=10", nil) || !r.wolfExited(cleanup, w.DockerSocket, w.ContainerID, w.ImageID) {
		return runner.ErrHost
	}
	if got, ok := w.runner(cleanup, r); !ok || got != "" || cleanup.Err() != nil {
		return runner.ErrHost
	}
	return l.clear()
}
