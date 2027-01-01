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
	return l.handoff(ctx, library, autoSave, attest, consume, nil)
}

func (l *Listener) handoff(ctx context.Context, library string, autoSave bool, attest func(context.Context, *net.UnixConn) bool, consume func() (runner.Game, bool), lease *Lease) error {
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
	kept := false
	defer func() {
		if !kept {
			conn.Close()
		}
	}()
	interrupt := context.AfterFunc(ctx, func() { conn.Close() })
	defer interrupt()
	if conn.SetDeadline(deadline) != nil || ctx.Err() != nil || !attest(ctx, conn) || ctx.Err() != nil || !time.Now().Before(deadline) {
		return runner.ErrHost
	}
	rom, ok := consume()
	if !ok || !rom.Valid(library) || len(rom) > maxSelection || strings.ContainsAny(string(rom), "\r\n") || ctx.Err() != nil {
		return runner.ErrHost
	}
	if rom.CoreFile() == runner.AzaharCore && (autoSave || lease != nil && (lease.Save != "" || lease.Checkpoint != "")) {
		return runner.ErrHost
	}
	line := string(rom) + "\n"
	if lease != nil && lease.Save != "" {
		if lease.Save != "event" {
			return runner.ErrHost
		}
		line += "save=event\n"
	}
	if autoSave {
		line += "autosave\n"
		if lease != nil && lease.Checkpoint != "" {
			if !ValidCheckpoint(lease.Checkpoint) {
				return runner.ErrHost
			}
			line += "checkpoint=" + lease.Checkpoint + "\n"
		}
		line += "\n"
	}
	if _, err := io.WriteString(conn, line); err != nil {
		return runner.ErrHost
	}
	if autoSave && lease != nil {
		if !interrupt() || ctx.Err() != nil || conn.SetDeadline(time.Time{}) != nil {
			return runner.ErrHost
		}
		lease.mu.Lock()
		defer lease.mu.Unlock()
		if lease.spent {
			return runner.ErrHost
		}
		lease.control = newControl(conn)
		kept = true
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

// ReceiveLaunch reads the selection for callers without live controls.
func ReceiveLaunch(ctx context.Context, socket, library string) (runner.Game, bool, error) {
	game, _, c, err := ReceiveControl(ctx, socket, library)
	if c != nil {
		c.Close()
	}
	return game, c != nil, err
}

// ReceiveControl transfers the stream only after a complete autosave head.
func ReceiveControl(ctx context.Context, socket, library string) (runner.Game, string, *Control, error) {
	var save string
	game, id, c, err := ReceiveSession(ctx, socket, library, &save)
	if save != "" {
		if c != nil {
			c.Close()
		}
		return "", "", nil, runner.ErrHost
	}
	return game, id, c, err
}

func ReceiveSession(ctx context.Context, socket, library string, save *string) (runner.Game, string, *Control, error) {
	*save = ""
	deadline, ok := ctx.Deadline()
	if !ok || !filepath.IsAbs(socket) {
		return "", "", nil, runner.ErrHost
	}
	conn, err := new(net.Dialer).DialContext(ctx, "unix", socket)
	if err != nil {
		return "", "", nil, runner.ErrHost
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	c := newControl(conn)
	if conn.SetDeadline(deadline) == nil {
		game, id, auto, ok := c.head(library, save)
		if ok && stop() && ctx.Err() == nil && conn.SetDeadline(time.Time{}) == nil {
			if auto {
				return game, id, c, nil
			}
			conn.Close()
			return game, "", nil, nil
		}
	}
	conn.Close()
	return "", "", nil, runner.ErrHost
}

func (c *Control) head(library string, save *string) (runner.Game, string, bool, bool) {
	line, err := c.line()
	game := runner.Game(strings.TrimSuffix(line, "\n"))
	if err != nil || len(game) > maxSelection || strings.ContainsRune(line, '\r') || !game.Valid(library) {
		return "", "", false, false
	}
	option, err := c.line()
	if game.CoreFile() == runner.AzaharCore && err == nil {
		return "", "", false, false
	}
	if err == nil && option == "save=event\n" {
		*save = "event"
		option, err = c.line()
	}
	if err == io.EOF && option == "" {
		return game, "", false, true
	}
	if err != nil || option != "autosave\n" {
		return "", "", false, false
	}
	line, err = c.line()
	var id string
	if err == nil && strings.HasPrefix(line, "checkpoint=") {
		id = strings.TrimSuffix(strings.TrimPrefix(line, "checkpoint="), "\n")
		if !ValidCheckpoint(id) {
			return "", "", false, false
		}
		line, err = c.line()
	}
	return game, id, true, err == nil && line == "\n"
}
