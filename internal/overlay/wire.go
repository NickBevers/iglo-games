// Package overlay draws over a game in Sway 1.9.
// Wayland core v1 and wlr layer shell v1, checked 2026-12-30.
package overlay

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const display = 1

type event struct {
	object uint32
	op     uint16
	args   []byte
}

var native = binary.NativeEndian

func (e event) word(n int) uint32 { return native.Uint32(e.args[n*4:]) }

type client struct {
	sock                   *net.UnixConn
	last                   uint32
	err                    error
	compositor, shm, shell uint32
}

func (c *client) id() uint32 { c.last++; return c.last }

func (c *client) send(obj uint32, op uint16, args ...any) {
	if c.err != nil {
		return
	}
	b := make([]byte, 8, 64)
	var rights []byte
	for _, arg := range args {
		switch v := arg.(type) {
		case *os.File:
			rights = syscall.UnixRights(int(v.Fd()))
		case string:
			b = native.AppendUint32(b, uint32(len(v)+1))
			b = append(append(b, v...), 0)
			for len(b)%4 != 0 {
				b = append(b, 0)
			}
		case int:
			b = native.AppendUint32(b, uint32(v))
		case uint32:
			b = native.AppendUint32(b, v)
		default:
			panic("bad request argument")
		}
	}
	native.PutUint32(b, obj)
	native.PutUint32(b[4:], uint32(len(b))<<16|uint32(op))
	c.sock.SetWriteDeadline(time.Now().Add(time.Second))
	n, _, err := c.sock.WriteMsgUnix(b, rights, nil)
	if err == nil && n != len(b) {
		err = io.ErrShortWrite
	}
	c.err = err
}

func (c *client) next() (event, error) {
	var h [8]byte
	if _, err := io.ReadFull(c.sock, h[:]); err != nil {
		return event{}, err
	}
	word := native.Uint32(h[4:])
	size := int(word >> 16)
	if size < 8 || size%4 != 0 {
		return event{}, errors.New("bad Wayland message")
	}
	e := event{native.Uint32(h[:]), uint16(word), make([]byte, size-8)}
	if _, err := io.ReadFull(c.sock, e.args); err != nil {
		return event{}, err
	}
	if e.object == display && e.op == 0 {
		return event{}, errors.New("Wayland request refused")
	}
	return e, nil
}

func connect(ctx context.Context) (*client, error) {
	path := os.Getenv("WAYLAND_DISPLAY")
	if path == "" {
		return nil, errors.New("no Wayland display")
	}
	if !filepath.IsAbs(path) {
		dir := os.Getenv("XDG_RUNTIME_DIR")
		if !filepath.IsAbs(dir) {
			return nil, errors.New("no Wayland runtime directory")
		}
		path = filepath.Join(dir, path)
	}
	d := net.Dialer{Timeout: time.Second}
	conn, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, err
	}
	c := &client{sock: conn.(*net.UnixConn), last: display}
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err = c.bind(); err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetReadDeadline(time.Time{})
	return c, nil
}

func (c *client) bind() error {
	registry, done := c.id(), c.id()
	c.send(display, 1, registry)
	c.send(display, 0, done)
	want := map[string]*uint32{"wl_compositor": &c.compositor, "wl_shm": &c.shm, "zwlr_layer_shell_v1": &c.shell}
	for c.err == nil {
		e, err := c.next()
		if err != nil {
			return err
		}
		if e.object == done {
			break
		}
		if e.object != registry || e.op != 0 || len(e.args) < 12 {
			continue
		}
		n := int(e.word(1))
		if n < 1 || n > len(e.args)-12 {
			continue
		}
		name := string(e.args[8 : 8+n-1])
		if id := want[name]; id != nil {
			*id = c.id()
			c.send(registry, 0, e.word(0), name, 1, *id)
			delete(want, name)
		}
	}
	if c.err != nil {
		return c.err
	}
	for name := range want {
		return fmt.Errorf("compositor lacks %s", name)
	}
	return nil
}
