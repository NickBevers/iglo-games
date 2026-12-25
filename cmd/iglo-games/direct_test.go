package main

import (
	"errors"
	"net"
	"os"
	"strings"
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
	peers, err := loadPeers(t.TempDir() + "/peers.json")
	if err != nil {
		t.Fatal(err)
	}
	l := peerListener{&queuedListener{pending: []net.Conn{guest, invalid, loopback, pi}}, peers}
	got, err := l.Accept()
	if err != nil || got != pi || got == nil || pi.closed || !guest.closed || !invalid.closed || !loopback.closed {
		t.Fatal("wrong client admission")
	}
	if _, err := l.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Fatal("listener error hidden")
	}
}

func TestConfiguredPeersReplacePiBeforeTLS(t *testing.T) {
	path := t.TempDir() + "/peers.json"
	data := `{"peers":["192.168.0.101","192.168.0.102"]}`
	if err := os.WriteFile(path, []byte(data+strings.Repeat(" ", 4096-len(data))), 0600); err != nil {
		t.Fatal(err)
	}
	peers, err := loadPeers(path)
	if err != nil {
		t.Fatal(err)
	}
	peer := func(n byte) *peerConn { return &peerConn{address: &net.TCPAddr{IP: net.IPv4(192, 168, 0, n)}} }
	pi, phone, guest, router := peer(100), peer(101), peer(103), peer(102)
	l := peerListener{&queuedListener{pending: []net.Conn{pi, phone, guest, router}}, peers}
	for _, want := range []*peerConn{phone, router} {
		if got, err := l.Accept(); err != nil || got != want || want.closed {
			t.Fatal("wrong peer admitted")
		}
	}
	if !pi.closed || !guest.closed {
		t.Fatal("unlisted peer left open")
	}
}

func TestRefuseInvalidPeers(t *testing.T) {
	const valid = `{"peers":["192.168.0.100"]}`
	for name, data := range map[string]string{
		"mode":            valid,
		"oversize":        valid + strings.Repeat(" ", 4097-len(valid)),
		"extra":           `{"peers":["192.168.0.100"],"extra":1}`,
		"duplicate field": `{"peers":["192.168.0.100"],"peers":["192.168.0.101"]}`,
		"duplicate peer":  `{"peers":["192.168.0.100","192.168.0.100"]}`,
		"ipv6":            `{"peers":["::1"]}`,
		"mapped":          `{"peers":["::ffff:192.168.0.100"]}`,
		"placeholder":     `{"peers":["192.168.0.PHONE"]}`,
		"empty":           `{"peers":[]}`,
		"missing":         `{}`,
		"trailing":        valid + valid,
		"nine":            `{"peers":["10.0.0.1","10.0.0.2","10.0.0.3","10.0.0.4","10.0.0.5","10.0.0.6","10.0.0.7","10.0.0.8","10.0.0.9"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := t.TempDir() + "/peers.json"
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if name == "mode" {
				if err := os.Chmod(path, 0644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := loadPeers(path); err == nil {
				t.Fatal("accepted invalid peers")
			}
		})
	}
}
