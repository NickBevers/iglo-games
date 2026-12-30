package trial

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
	"github.com/NickBevers/iglo-games/internal/runner"
)

var testCheckpoint = strings.Repeat("0", 23) + "-" + strings.Repeat("A", 26)

func TestControlHead(t *testing.T) {
	for _, tail := range []string{"autosave", "autosave\n", "autosave\ncheckpoint=" + testCheckpoint + "\n", "autosave\ncheckpoint=x\n\n", "autosave\nunknown\n\n", "unknown\n", "checkpoint=" + testCheckpoint + "\n\n", "autosave\r\n\n", strings.Repeat("x", 1100)} {
		l, dir, socket := fixture(t)
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		go func() {
			conn, err := l.socket.AcceptUnix()
			if err == nil {
				io.WriteString(conn, string(game)+"\n"+tail)
				conn.Close()
			}
		}()
		_, _, c, err := ReceiveControl(ctx, socket, dir)
		cancel()
		if err == nil || c != nil {
			t.Fatalf("accepted %q", tail)
		}
	}
}

func TestControlSurvivesAdmission(t *testing.T) {
	l, dir, socket := fixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	lease := &Lease{listener: l, device: "tv", id: "id", Checkpoint: testCheckpoint, run: Run{AutoSave: true}, claimed: true}
	done := make(chan error, 1)
	go func() {
		done <- l.handoff(ctx, dir, true, func(context.Context, *net.UnixConn) bool { return true }, func() (runner.Game, bool) { return runner.Game(game), true }, lease)
	}()
	rom, id, peer, err := ReceiveControl(ctx, socket, dir)
	if err != nil || rom != runner.Game(game) || id != testCheckpoint || peer == nil {
		t.Fatal(rom, id, err)
	}
	defer peer.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	cancel()
	lease.endAdmission()
	c, err := lease.Control("tv", "id")
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"other", "id"}, {"tv", "other"}} {
		if _, err := lease.Control(pair[0], pair[1]); err != ErrLaunch {
			t.Fatal("wrong owner")
		}
	}
	go peer.Serve(t.Context())
	if _, err := c.Save(t.Context(), ""); err != ErrUnavailable {
		t.Fatal(err)
	}
	if err := c.Load(t.Context(), id); err != ErrUnavailable {
		t.Fatal(err)
	}
	if _, err := c.Pause(t.Context(), false); err != ErrUnavailable {
		t.Fatal(err)
	}
	lease.Close()
	if _, err := lease.Control("tv", "id"); err != ErrLaunch {
		t.Fatal("still running")
	}
}

func TestControlFailure(t *testing.T) {
	for _, reply := range []string{"exit", "close", "garbage\n", strings.Repeat("x", 1025), "{\"ok\":true,\"id\":\"../bad\"}\n", "{\"ok\":true,\"ok\":true}\n", "{\"ok\":true,\"extra\":1}\n", "{\"error\":\"unexpected\"}\n"} {
		a, b := net.Pipe()
		c := newControl(a)
		ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
		result := make(chan error, 1)
		go func() { _, err := c.Save(ctx, "name"); result <- err }()
		if _, err := bufio.NewReader(b).ReadString('\n'); err != nil {
			t.Fatal(err)
		}
		switch reply {
		case "close":
			l, _, _ := fixture(t)
			lease := Lease{listener: l, id: "id", spent: true, control: c, admitted: true, device: "tv", Release: func(context.Context, string, runner.Game) error { return nil }}
			lease.Cancel("tv", "id")
			if !lease.releaseRequested() {
				t.Fatal("release blocked")
			}
			lease.Close()
			if ctx.Err() != nil {
				t.Fatal("teardown waited for timeout")
			}
		case "exit":
			b.Close()
		default:
			io.WriteString(b, reply)
		}
		if err := <-result; err != runner.ErrHost {
			t.Fatal(reply, err)
		}
		cancel()
		if _, err := c.Pause(t.Context(), true); err != runner.ErrHost {
			t.Fatal("stream reused")
		}
		b.Close()
	}
}

func TestControlOperations(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	c := newControl(a)
	defer c.Close()
	go func() {
		d := json.NewDecoder(b)
		for _, r := range []response{{OK: true, ID: testCheckpoint}, {OK: true}, {OK: true}, {Error: "session_busy"}, {Error: "disk_full"}} {
			var q command
			if d.Decode(&q) != nil {
				return
			}
			json.NewEncoder(b).Encode(r)
		}
	}()
	ctx := t.Context()
	if id, err := c.Save(ctx, "name"); err != nil || id != testCheckpoint {
		t.Fatal(id, err)
	}
	if err := c.Load(ctx, testCheckpoint); err != nil {
		t.Fatal(err)
	}
	if got, err := c.Pause(ctx, true); err != nil || !got {
		t.Fatal(err)
	}
	if err := c.Load(ctx, testCheckpoint); err != runner.ErrBusy {
		t.Fatal(err)
	}
	if _, err := c.Save(ctx, ""); err != checkpoint.ErrSpace {
		t.Fatal(err)
	}

}

func TestControlSession(t *testing.T) {
	_, dir, _ := fixture(t)
	profile := t.TempDir()
	cfg := runner.Config{Profile: profile, Library: dir, RetroArch: dir + "/retroarch", Core: dir + "/core", AutoSave: true}
	const emu = `#!/bin/sh
if [ "$1" = "--features" ]; then
 printf 'Features:\nIglo checkpoint stdin v1\n'
 exit 0
fi
trap "exit 0" TERM
status=PLAYING
while read -r cmd; do
 case "$cmd" in
 "IGLO_CHECKPOINT_SAVE 1")
  echo state > saves/tmp
  mv saves/tmp "saves/Test Game.state.iglo-auto" ;;
 GET_STATUS) echo "GET_STATUS $status GBA" ;;
 PAUSE_TOGGLE) if [ "$status" = PLAYING ]; then status=PAUSED; else status=PLAYING; fi ;;
 "LOAD_STATE_SLOT 1000") test -s "saves/Test Game.state1000" || exit 1; echo "$cmd" ;;
 esac
done
`
	if os.MkdirAll(profile+"/.config/retroarch", 0700) != nil || os.Mkdir(profile+"/saves", 0700) != nil ||
		os.WriteFile(profile+"/.config/retroarch/retroarch.cfg", nil, 0600) != nil ||
		os.WriteFile(cfg.Core, []byte("core"), 0600) != nil || os.WriteFile(cfg.RetroArch, []byte(emu), 0700) != nil {
		t.Fatal("fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	a, b := net.Pipe()
	host, peer := newControl(a), newControl(b)
	defer host.Close()
	ready := make(chan struct{})
	opened := make(chan context.Context, 1)
	cfg.Menu = func(ctx context.Context, _ *runner.Session, _ context.CancelFunc) { opened <- ctx }
	cfg.OnSession = func(s *runner.Session) { peer.OnSession(s); close(ready) }
	go peer.Serve(ctx)
	done := make(chan error, 1)
	go func() { done <- cfg.Run(ctx, game) }()
	select {
	case <-ready:
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for _, pause := range []bool{true, false} {
		if _, err := host.Pause(ctx, pause); err != nil {
			t.Fatal(err)
		}
	}
	menu := <-opened
	if _, err := peer.session.Load().SetPaused(menu, true); err != nil {
		t.Fatal(err)
	}
	if got, err := host.Pause(ctx, false); err != nil || !got {
		t.Fatal(got, err)
	}
	if _, err := peer.session.Load().SetPaused(menu, false); err != nil {
		t.Fatal(err)
	}
	id, err := host.Save(ctx, "Before")
	if err != nil {
		t.Fatal(err)
	}
	store, err := checkpoint.Open(profile)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	key, err := checkpoint.GameID(string(game))
	if err != nil {
		t.Fatal(err)
	}
	list, err := store.List(key)
	if err != nil || len(list) != 1 || list[0].ID != id || list[0].Name != "Before" {
		t.Fatal(list, err)
	}
	if err := store.Delete(key, id); err != nil {
		t.Fatal(err)
	}
	if err := host.Load(ctx, id); err != checkpoint.ErrMissing {
		t.Fatal(err)
	}
	id, err = host.Save(ctx, "Next")
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Load(ctx, id); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestControlLateReply(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	c := newControl(a)
	defer c.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := c.Save(ctx, ""); result <- err }()
	d := json.NewDecoder(b)
	var q command
	if err := d.Decode(&q); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-result:
		if err != context.Canceled {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("caller blocked")
	}
	short, stop := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer stop()
	if _, err := c.Pause(short, true); err != context.DeadlineExceeded {
		t.Fatal(err)
	}
	go func() {
		json.NewEncoder(b).Encode(response{OK: true, ID: testCheckpoint})
		if d.Decode(&q) == nil && q.Op == "pause" {
			json.NewEncoder(b).Encode(response{OK: true})
		}
	}()
	next, end := context.WithTimeout(t.Context(), time.Second)
	defer end()
	if _, err := c.Pause(next, false); err != nil {
		t.Fatal(err)
	}
}

func TestControlRunnerTimeout(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	c := newControl(a)
	c.timeout = 25 * time.Millisecond
	defer c.Close()
	if _, err := c.Pause(t.Context(), true); err != runner.ErrHost {
		t.Fatal(err)
	}
	if _, err := b.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal(err)
	}
}

func TestEventClaim(t *testing.T) {
	for _, auto := range []bool{false, true} {
		l, dir, socket := fixture(t)
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		lease := &Lease{Save: "event"}
		if auto {
			lease.Checkpoint = testCheckpoint
		}
		done := make(chan error, 1)
		go func() {
			done <- l.handoff(ctx, dir, auto, func(context.Context, *net.UnixConn) bool { return true }, func() (runner.Game, bool) { return runner.Game(game), true }, lease)
		}()
		var save string
		rom, id, c, err := ReceiveSession(ctx, socket, dir, &save)
		if err != nil || rom != runner.Game(game) || save != "event" || id != lease.Checkpoint || (c != nil) != auto {
			t.Fatal(rom, id, save, err)
		}
		if err = <-done; err != nil {
			t.Fatal(err)
		}
		if c != nil {
			c.Close()
			lease.control.Close()
		}
		cancel()
	}
}
