package trial

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
)

const game runner.GBA = "roms/gba/Test Game.gba"

func fixture(t *testing.T) (*Listener, string, string) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "trial-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := os.MkdirAll(dir+"/roms/gba", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, string(game)), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	l, err := Listen(dir, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, dir, dir + "/claim/launch.sock"
}

func TestSingleClaim(t *testing.T) {
	l, dir, socket := fixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	replies := make(chan runner.GBA, 8)
	for range cap(replies) {
		go func() {
			rom, _ := Receive(ctx, socket, dir)
			replies <- rom
		}()
	}
	calls := 0
	err := l.Serve(ctx, dir, func(context.Context, *net.UnixConn) bool { return true }, func() (runner.GBA, bool) {
		calls++
		return game, true
	})
	if err != nil {
		t.Fatal(err)
	}
	successes := 0
	for range cap(replies) {
		switch rom := <-replies; rom {
		case game:
			successes++
		case "":
		default:
			t.Fatal(rom)
		}
	}
	if successes != 1 || calls != 1 {
		t.Fatalf("%d consumed, %d delivered", calls, successes)
	}
	if next, err := Listen(dir, os.Getuid()); err == nil {
		next.Close()
		t.Fatal("rearmed a spent directory")
	}
}

func TestDenyClaim(t *testing.T) {
	for _, name := range []string{"unknown peer", "stale reservation", "cancel during check", "expired", "bad selection", "missing attestation"} {
		t.Run(name, func(t *testing.T) {
			l, dir, socket := fixture(t)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			request, stopRequest := context.WithTimeout(t.Context(), 3*time.Second)
			defer stopRequest()
			client := make(chan runner.GBA, 1)
			go func() {
				rom, _ := Receive(request, socket, dir)
				client <- rom
			}()
			attest := func(context.Context, *net.UnixConn) bool {
				if name == "cancel during check" {
					cancel()
				}
				return name != "unknown peer"
			}
			if name == "expired" {
				var stop context.CancelFunc
				ctx, stop = context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
				defer stop()
			}
			if name == "missing attestation" {
				attest = nil
			}
			err := l.Serve(ctx, dir, attest, func() (runner.GBA, bool) {
				switch name {
				case "stale reservation":
					return "", false
				case "bad selection":
					return "roms/gba/../Test.gba", true
				default:
					t.Fatal("consumed")
					return "", false
				}
			})
			if err == nil || <-client != "" {
				t.Fatal("claim accepted")
			}
		})
	}
}

func TestIncompleteReply(t *testing.T) {
	l, dir, socket := fixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := Receive(ctx, socket, dir)
		result <- err
	}()
	deadline, _ := ctx.Deadline()
	if err := l.socket.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	conn, err := l.socket.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte(game)); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if <-result == nil {
		t.Fatal("truncated path accepted")
	}
}

func TestClaimCarriesAutosaveOnlyWhenEnabled(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		l, dir, socket := fixture(t)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		served := make(chan error, 1)
		go func() {
			served <- l.serveGame(ctx, dir, enabled, func(context.Context, *net.UnixConn) bool {
				return true
			}, func() (runner.Game, bool) { return runner.Game(game), true })
		}()
		got, flag, err := ReceiveLaunch(ctx, socket, dir)
		serveErr := <-served
		cancel()
		if err != nil || serveErr != nil || got != runner.Game(game) || flag != enabled {
			t.Fatalf("claim = %q, %v, %v; server = %v", got, flag, err, serveErr)
		}
	}
}
