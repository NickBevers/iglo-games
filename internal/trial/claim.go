// Package trial hands one catalog selection to a disposable Wolf runner.
package trial

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
)

type Listener struct {
	socket *net.UnixListener
	used   atomic.Bool
}

// Listen requires a fresh host owned run directory. Keep claim in place
// through reconciliation, even when setup fails or the socket closes.
func Listen(runDir string, uid int) (*Listener, error) {
	dir := filepath.Join(runDir, "claim")
	if !filepath.IsAbs(runDir) || uid < 0 || os.Mkdir(dir, 0700) != nil {
		return nil, runner.ErrHost
	}
	path := filepath.Join(dir, "launch.sock")
	socket, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, runner.ErrHost
	}
	if os.Chmod(path, 0600) != nil || os.Chown(path, uid, -1) != nil || os.Chmod(dir, 0711) != nil {
		socket.Close()
		return nil, runner.ErrHost
	}
	return &Listener{socket: socket}, nil
}

func (l *Listener) Close() error { return l.socket.Close() }

// Serve burns this listener on the first attempt. Attest must verify the
// peer and its fresh launch under a host lease held through cleanup.
// Consume must atomically recheck ownership, cancellation and expiry for
// that same reservation. A failed write never rolls back consumption.
func (l *Listener) Serve(ctx context.Context, library string, attest func(context.Context, *net.UnixConn) bool, consume func() (runner.GBA, bool)) error {
	if consume == nil {
		return runner.ErrHost
	}
	return l.ServeGame(ctx, library, attest, func() (runner.Game, bool) {
		rom, ok := consume()
		return runner.Game(rom), ok && rom.Valid(library)
	})
}

// ServeGame uses the same one-shot admission for each supported console.
func (l *Listener) ServeGame(ctx context.Context, library string, attest func(context.Context, *net.UnixConn) bool, consume func() (runner.Game, bool)) error {
	return l.serveGame(ctx, library, false, attest, consume)
}

func (l *Listener) serveGame(ctx context.Context, library string, autoSave bool, attest func(context.Context, *net.UnixConn) bool, consume func() (runner.Game, bool)) error {
	if !l.used.CompareAndSwap(false, true) {
		return runner.ErrHost
	}
	defer l.Close()
	deadline, ok := ctx.Deadline()
	if !ok || attest == nil || consume == nil || l.socket.SetDeadline(deadline) != nil {
		return runner.ErrHost
	}
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	conn, err := l.socket.AcceptUnix()
	l.Close()
	if err != nil {
		return runner.ErrHost
	}
	defer conn.Close()
	interrupt := context.AfterFunc(ctx, func() { conn.Close() })
	defer interrupt()
	if conn.SetDeadline(deadline) != nil || ctx.Err() != nil || !attest(ctx, conn) || ctx.Err() != nil || !time.Now().Before(deadline) {
		return runner.ErrHost
	}
	rom, ok := consume()
	if !ok || !rom.Valid(library) || len(rom) > maxSelection || strings.ContainsAny(string(rom), "\r\n") || ctx.Err() != nil {
		return runner.ErrHost
	}
	line := string(rom) + "\n"
	if autoSave {
		line += "autosave\n"
	}
	if _, err := io.WriteString(conn, line); err != nil {
		return runner.ErrHost
	}
	return nil
}

// Receive sends no input. Require a complete line and EOF so a truncated
// reply cannot select a different file.
func Receive(ctx context.Context, socket, library string) (runner.GBA, error) {
	game, err := ReceiveGame(ctx, socket, library)
	if err != nil || !runner.GBA(game).Valid(library) {
		return "", runner.ErrHost
	}
	return runner.GBA(game), nil
}

const maxSelection = 512

// ReceiveGame accepts only one complete, validated game path.
func ReceiveGame(ctx context.Context, socket, library string) (runner.Game, error) {
	game, autoSave, err := ReceiveLaunch(ctx, socket, library)
	if autoSave {
		return "", runner.ErrHost
	}
	return game, err
}

// ReceiveLaunch adds an optional trusted flag after the validated game path.
func ReceiveLaunch(ctx context.Context, socket, library string) (runner.Game, bool, error) {
	deadline, ok := ctx.Deadline()
	if !ok || !filepath.IsAbs(socket) {
		return "", false, runner.ErrHost
	}
	conn, err := new(net.Dialer).DialContext(ctx, "unix", socket)
	if err != nil {
		return "", false, runner.ErrHost
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if conn.SetDeadline(deadline) != nil {
		return "", false, runner.ErrHost
	}
	const limit = maxSelection + len("\nautosave\n")
	data, err := io.ReadAll(io.LimitReader(conn, int64(limit+1)))
	if err != nil || len(data) == 0 || len(data) > limit || data[len(data)-1] != '\n' {
		return "", false, runner.ErrHost
	}
	path, option, found := strings.Cut(string(data[:len(data)-1]), "\n")
	rom := runner.Game(path)
	if len(rom) > maxSelection || !rom.Valid(library) || strings.ContainsAny(path, "\r\n") || found && option != "autosave" || ctx.Err() != nil {
		return "", false, runner.ErrHost
	}
	return rom, found, nil
}
