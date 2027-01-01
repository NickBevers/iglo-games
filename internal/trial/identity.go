package trial

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
)

// Run is issued by the trusted supervisor for a single admission. ContainerID
// comes from its creation event, never from a process inside the container.
// Keep the exclusive host lease until the runner and Wolf have both exited.
type Run struct {
	ClientID                 uint64
	UID                      uint32
	ContainerID, ImageID     string
	RunDir, Profile, Library string
	Prepared, Expires        time.Time
	AutoSave                 bool `json:"-"`
	// Runtime contains the exact additional binds for this compositor and core.
	Runtime []Bind
}

// FDSBind exposes only the system directory beside the ROM mount.
func (r Run) FDSBind() Bind {
	return Bind{Source: r.Library + "/bios/fds", Destination: "/library/bios/fds"}
}

type Bind struct {
	Source, Destination string
	Writable            bool
}

var (
	runName  = regexp.MustCompile("^[0-9a-f]{32}$")
	objectID = regexp.MustCompile("^[0-9a-f]{64}$")
)

// Docker Engine 26.1.5 API v1.45, ContainerInspectResponse. Checked 2026-12-21.
// Decode only the metadata needed to make the decision. Never log the body.
type inspection struct {
	ID, Name, Image string
	Created         time.Time
	RestartCount    *int
	State           struct {
		Status                            string
		Running, Paused, Restarting, Dead *bool
		Pid                               *int
		StartedAt, FinishedAt             time.Time
	}
	HostConfig struct {
		NetworkMode   string
		RestartPolicy struct{ Name string }
		Privileged    *bool
		CapAdd        []string
		CapDrop       []string
	}
	Mounts []struct {
		Source, Destination, Type string
		RW                        *bool
	}
}

func clean(p string) bool { return filepath.IsAbs(p) && p != "/" && filepath.Clean(p) == p }

func validImage(id string) bool {
	return strings.HasPrefix(id, "sha256:") && objectID.MatchString(strings.TrimPrefix(id, "sha256:"))
}

func (r Run) validTemplate() bool {
	return r.ClientID != 0 && r.UID != 0 && r.UID != ^uint32(0) &&
		validImage(r.ImageID) &&
		clean(r.RunDir) && runName.MatchString(filepath.Base(r.RunDir)) && clean(r.Library) && clean(r.Profile)
}

func (r Run) valid() bool {
	return r.validTemplate() && objectID.MatchString(r.ContainerID) && !r.Prepared.IsZero() && r.Expires.After(r.Prepared) && r.Expires.Sub(r.Prepared) <= 30*time.Second
}

// Wolf's fake-udev needs NET_ADMIN to announce a returning pad. Older
// seeds add nothing. Reject every other capability, and NET_ADMIN without
// the NET_RAW drop. Docker keeps the spelling of the config.
func inputCaps(add, drop []string) bool {
	name := func(s string) string { return strings.TrimPrefix(strings.ToUpper(s), "CAP_") }
	return len(add) == 0 || len(add) == 1 && name(add[0]) == "NET_ADMIN" &&
		slices.ContainsFunc(drop, func(s string) bool { return name(s) == "NET_RAW" || name(s) == "ALL" })
}

// Wolf facb8e0, runners/docker.cpp and sessions/common.cpp, checked 2026-12-21.
// The session suffix alone repeats. Require a fresh name and exact claim bind.
func (r Run) matches(c inspection) bool {
	name := "/iglo_gba_" + filepath.Base(r.RunDir) + "_" + strconv.FormatUint(r.ClientID, 10)
	if !r.valid() || c.ID != r.ContainerID || c.Name != name || c.Image != r.ImageID ||
		c.RestartCount == nil || *c.RestartCount != 0 || !c.Created.After(r.Prepared) ||
		c.State.StartedAt.Before(c.Created) || !c.State.StartedAt.Before(r.Expires) ||
		c.HostConfig.NetworkMode != "none" || c.HostConfig.Privileged == nil || *c.HostConfig.Privileged || !inputCaps(c.HostConfig.CapAdd, c.HostConfig.CapDrop) {
		return false
	}
	expected := map[string]Bind{}
	for _, b := range append([]Bind{
		{r.RunDir + "/claim", "/run/iglo-claim", false},
		{r.RunDir + "/iglo-games-gba", "/opt/iglo/iglo-games-gba", false},
		{r.RunDir + "/run-gba", "/opt/iglo/run-gba", false},
		{r.RunDir + "/startup-app.sh", "/opt/gow/startup-app.sh", false},
		{r.Library + "/roms", "/library/roms", false},
		{r.Profile, "/home/retro", true},
	}, r.Runtime...) {
		if _, ok := expected[b.Destination]; ok || !clean(b.Source) || !clean(b.Destination) {
			return false
		}
		expected[b.Destination] = b
	}
	for _, m := range c.Mounts {
		b, ok := expected[m.Destination]
		if !ok || m.Type != "bind" || m.Source != b.Source || m.RW == nil || *m.RW != b.Writable {
			return false
		}
		delete(expected, m.Destination)
	}
	s := c.State
	return len(expected) == 0 && s.Pid != nil && s.Running != nil && s.Paused != nil && !*s.Paused &&
		s.Restarting != nil && !*s.Restarting && s.Dead != nil && !*s.Dead
}

// Only the host supervisor may call this. Use a scoped, local Docker inspection
// endpoint. The catalog and the game container never need access to it.
func inspectContainer(ctx context.Context, socket, id string) (inspection, bool) {
	if !objectID.MatchString(id) || !clean(socket) || ctx.Err() != nil {
		return inspection{}, false
	}
	var c inspection
	ok := localRequest(ctx, socket, http.MethodGet, "/v1.45/containers/"+id+"/json", &c)
	return c, ok && c.ID == id
}

// The supervisor uses fixed local routes. Deny redirects and bound replies.
// Session lists include credentials. Never retain or log the response.
func localRequest(ctx context.Context, socket, method, path string, dst any) bool {
	if !clean(socket) || ctx.Err() != nil {
		return false
	}
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	// Docker stop?t=10 waits for the dedicated Wolf process to exit.
	// The client must allow that grace period plus a response. Ordinary
	// inspection and session reads remain short. The parent deadline wins.
	timeout := 2 * time.Second
	if method == http.MethodPost && strings.HasSuffix(path, "/stop?t=10") {
		timeout = 12 * time.Second
	}
	client := http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, method, "http://localhost"+path, nil)
	if err != nil {
		return false
	}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if dst == nil {
		return res.StatusCode == http.StatusNoContent && ctx.Err() == nil
	}
	if res.StatusCode != http.StatusOK {
		return false
	}
	const maxBody = 1 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || len(body) > maxBody || json.Unmarshal(body, dst) != nil || ctx.Err() != nil {
		return false
	}
	return true
}

func (r Run) running(ctx context.Context, socket string) bool {
	c, ok := inspectContainer(ctx, socket, r.ContainerID)
	return ok && r.matches(c) && c.State.Status == "running" && *c.State.Running && *c.State.Pid > 0 && c.State.FinishedAt.IsZero()
}

// Exited rejects missing containers and inspection errors. A positive result
// still requires independent session teardown before a new admission.
func (r Run) Exited(ctx context.Context, socket string) bool {
	c, ok := inspectContainer(ctx, socket, r.ContainerID)
	return ok && r.matches(c) && c.stopped()
}

// ServeRun accepts one caller on the matching reservation socket. A failed
// identity check spends the listener. It never gives another peer a turn.
func (l *Listener) ServeRun(ctx context.Context, r Run, socket string, consume func() (runner.Game, bool)) error {
	return l.serveRun(ctx, r, socket, consume, nil)
}

func (l *Listener) serveRun(ctx context.Context, r Run, socket string, consume func() (runner.Game, bool), lease *Lease) error {
	if !r.valid() || l.socket.Addr().String() != r.RunDir+"/claim/launch.sock" {
		l.Close()
		return runner.ErrHost
	}
	ctx, cancel := context.WithDeadline(ctx, r.Expires)
	defer cancel()
	return l.handoff(ctx, r.Library, r.AutoSave, func(ctx context.Context, conn *net.UnixConn) bool {
		return r.attest(ctx, conn, socket)
	}, consume, lease)
}
