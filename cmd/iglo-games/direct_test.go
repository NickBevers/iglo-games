package main

import (
	"errors"
	"net"
	"testing"
)

func TestDirectCatalogRequiresExactSettings(t *testing.T) {
	const uid = 6789
	valid := launchOptions{direct: "/run/iglo-direct/broker.sock", library: "/data/games", address: "192.168.0.221:28476"}
	if got, err := valid.socket("gaming", uid); err != nil || got != valid.direct {
		t.Fatal("direct catalog refused")
	}
	checkRefused := func(o launchOptions, host string, uid int) {
		t.Helper()
		if got, err := o.socket(host, uid); err == nil || got != "" {
			t.Fatal("unexpected permission", host, uid, o)
		}
	}
	checkRefused(valid, "gaming", 0)
	checkRefused(valid, "iglo-wolf-lab", uid)
	bad := valid
	bad.lab = "/run/lab.sock"
	checkRefused(bad, "gaming", uid)
	bad = valid
	bad.address = ":28476"
	checkRefused(bad, "gaming", uid)
	bad = valid
	bad.direct = "/run/other.sock"
	checkRefused(bad, "gaming", uid)
	bad = valid
	bad.library = "/data/other"
	checkRefused(bad, "gaming", uid)
	normal := launchOptions{library: valid.library, address: valid.address}
	if got, err := normal.socket("gaming", uid); err != nil || got != "" {
		t.Fatal("direct mode enabled by default")
	}
	lab := launchOptions{lab: "/run/lab.sock"}
	checkRefused(lab, "gaming", uid)
	if got, err := lab.socket("iglo-wolf-lab", uid); err != nil || got != lab.lab {
		t.Fatal("lab disabled")
	}
}

// Only RemoteAddr and Close are available. Any read or write before
// admission, including a TLS handshake, fails this test.
type peerConn struct {
	net.Conn
	address net.Addr
	closed  bool
}

func (c *peerConn) RemoteAddr() net.Addr { return c.address }
func (c *peerConn) Close() error         { c.closed = true; return nil }

type queuedListener struct {
	net.Listener
	pending []net.Conn
}

func (l *queuedListener) Accept() (net.Conn, error) {
	if len(l.pending) == 0 {
		return nil, net.ErrClosed
	}
	c := l.pending[0]
	l.pending = l.pending[1:]
	return c, nil
}

func TestOnlyPiReachesTLS(t *testing.T) {
	guest := &peerConn{address: &net.TCPAddr{IP: net.ParseIP("192.168.0.101")}}
	invalid := &peerConn{address: &net.UDPAddr{IP: net.ParseIP("192.168.0.100")}}
	loopback := &peerConn{address: &net.TCPAddr{IP: net.ParseIP("127.0.0.1")}}
	pi := &peerConn{address: &net.TCPAddr{IP: net.ParseIP("192.168.0.100"), Port: 42000}}
	l := piListener{&queuedListener{pending: []net.Conn{guest, invalid, loopback, pi}}}
	got, err := l.Accept()
	if err != nil || got != pi || got == nil || pi.closed || !guest.closed || !invalid.closed || !loopback.closed {
		t.Fatal("wrong client admission")
	}
	if _, err := l.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Fatal("listener error hidden")
	}
}
