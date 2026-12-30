package broker

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
)

const catalogUID = 12345

func TestLinuxBroker(t *testing.T) {
	if path := os.Getenv("IGLO_TEST_CATALOG_SOCKET"); path != "" {
		runCatalog(t, path)
		return
	}
	if os.Geteuid() != 0 {
		t.Skip("needs root to run the catalog under a different UID")
	}
	dir, err := os.MkdirTemp("/run", "broker-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err := os.Chmod(dir, 0711); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "broker.sock")
	if _, err := NewClient(path); err == nil {
		t.Fatal("root catalog accepted")
	}
	if _, err := Listen(path, 0, fakeHost{}); err == nil {
		t.Fatal("root UID allowed")
	}
	for _, p := range []string{"@abstract", "relative.sock", dir + "/../test", "/tmp/socket"} {
		if trustedPath(p) {
			t.Fatalf("untrusted path accepted %s", p)
		}
	}
	if err := os.Symlink(dir, dir+"/link"); err != nil || trustedPath(dir+"/link/broker.sock") {
		t.Fatal("symlink check failed")
	}
	var prepared, cancelled atomic.Int32
	interrupted := make(chan struct{}, 1)
	h := fakeHost{
		prepare: func(ctx context.Context, device, request, id string, autoSave bool) (string, error) {
			prepared.Add(1)
			if device != "tv" || id != game {
				t.Error("wrong TV or game")
			}
			switch request {
			case "first":
				return reservationID, nil
			case "busy":
				return "", runner.ErrBusy
			case "wait":
				<-ctx.Done()
				interrupted <- struct{}{}
				return "", ctx.Err()
			default:
				t.Error("unexpected request")
				return "", runner.ErrHost
			}
		},
		cancel: func(d, id string) {
			if d != "tv" || id != reservationID {
				t.Error("wrong cancellation")
			}
			cancelled.Add(1)
		},
	}
	s, err := Listen(path, catalogUID, historyHost{h})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0600 || info.Sys().(*syscall.Stat_t).Uid != catalogUID {
		t.Fatal("socket permissions")
	}
	if _, err := Listen(path, catalogUID, historyHost{h}); err == nil {
		t.Fatal("live socket replaced")
	}
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	// Root may bypass socket permissions, but never the peer check.
	if _, err := (&Client{path}).Prepare(ctx, "tv", "first", game, false); !errors.Is(err, runner.ErrHost) {
		t.Fatal("wrong UID admitted")
	}

	// The temporary go test executable can be in a private directory.
	binary := dir + "/test"
	src, err := os.Open("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.OpenFile(binary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(dst, src)
	if dst.Close() != nil || err != nil || os.Chmod(binary, 0755) != nil {
		t.Fatal("copy test executable")
	}
	child := exec.CommandContext(ctx, binary, "-test.run=^TestLinuxBroker$")
	child.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: catalogUID, Gid: catalogUID}}
	child.Env = []string{"IGLO_TEST_CATALOG_SOCKET=" + path, "GORACE=atexit_sleep_ms=0"}
	if output, err := child.CombinedOutput(); err != nil {
		t.Fatalf("catalog: %s %v", output, err)
	}
	select {
	case <-interrupted:
	case <-time.After(2 * time.Second):
		t.Fatal("client cancellation did not reach host")
	}
	if prepared.Load() != 3 || cancelled.Load() != 1 {
		t.Fatalf("host calls prepare %d cancel %d", prepared.Load(), cancelled.Load())
	}
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("listener leaked")
	}
}

func runCatalog(t *testing.T, path string) {
	c, err := NewClient(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if ids, err := c.Recent(ctx, "tv"); err != nil || len(ids) != 20 || ids[0] != game+":event" || ids[19] != "T"+game[1:]+":event" {
		t.Fatal("recent list truncated", err)
	}
	if err := c.RemoveRecent(ctx, "tv", game, "event"); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveRecent(ctx, "disabled", game, ""); err != errors.ErrUnsupported {
		t.Fatal(err)
	}
	if _, err := c.Recent(ctx, "disabled"); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatal("legacy broker not recognized")
	}
	if _, err := c.Recent(ctx, "other"); !errors.Is(err, runner.ErrHost) {
		t.Fatal("wrong TV history accepted")
	}
	if got, err := c.Prepare(ctx, "tv", "first", game, false); err != nil || got != reservationID {
		t.Fatalf("prepare %q %v", got, err)
	}
	if _, err := c.Prepare(ctx, "tv", "busy", game, false); !errors.Is(err, runner.ErrBusy) {
		t.Fatal("busy error missing")
	}
	if err := c.CancelContext(ctx, "tv", reservationID); err != nil {
		t.Fatal(err)
	}
	if got := c.call(ctx, "cancel tv "+reservationID+" extra"); got != "invalid_request" {
		t.Fatalf("malformed %q", got)
	}
	if got := c.call(ctx, strings.Repeat("a", maxPacket+1)); got != "" {
		t.Fatal("oversized packet accepted")
	}
	conn, err := net.Dial("unixpacket", path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if peer(conn.(*net.UnixConn), catalogUID) {
		t.Fatal("wrong server UID accepted")
	}
	waiting, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	if _, err := c.Prepare(waiting, "tv", "wait", game, false); !errors.Is(err, runner.ErrHost) || waiting.Err() == nil {
		t.Fatal("no timeout")
	}
}
