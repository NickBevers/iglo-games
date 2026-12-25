package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"syscall"
)

const (
	directSocket  = "/run/iglo-direct/broker.sock"
	directAddress = "192.168.0.221:28476"
	directLibrary = "/data/games"
)

type launchOptions struct {
	lab, direct      string
	library, address string
}

// The default catalog has no broker. Keep each opt in tied to its host.
// The supervisor checks the catalog UID on every connection.
func (o launchOptions) socket(host string, uid int) (string, error) {
	switch {
	case o.direct != "":
		if o.lab != "" || host != "gaming" || uid <= 0 || o.direct != directSocket || o.address != directAddress || o.library != directLibrary {
			return "", errors.New("invalid direct launch host or settings")
		}
		return o.direct, nil
	case o.lab != "":
		if host != "iglo-wolf-lab" {
			return "", errors.New("launch broker requires the isolated lab")
		}
		return o.lab, nil
	default:
		return "", nil
	}
}

type peerSet map[netip.Addr]bool

// Go 1.27.1 encoding/json/stream.go, checked 2026-12-25.
// Read the sole field by name so repeated keys cannot replace the list.
func loadPeers(path string) (peerSet, error) {
	const limit = 4096
	invalid := errors.New("invalid direct catalog peers file")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return peerSet{netip.MustParseAddr("192.168.0.100"): true}, nil
	}
	if err != nil || info.Mode() != 0600 || info.Size() > limit {
		return nil, invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || opened.Mode() != 0600 || int(opened.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return nil, invalid
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return nil, invalid
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	start, err := dec.Token()
	if err != nil || start != json.Delim('{') {
		return nil, invalid
	}
	field, err := dec.Token()
	var addresses []string
	if err != nil || field != "peers" || dec.Decode(&addresses) != nil || len(addresses) < 1 || len(addresses) > 8 {
		return nil, invalid
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') {
		return nil, invalid
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, invalid
	}
	peers := make(peerSet)
	for _, address := range addresses {
		ip, err := netip.ParseAddr(address)
		if err != nil || !ip.Is4() || peers[ip] {
			return nil, invalid
		}
		peers[ip] = true
	}
	return peers, nil
}

type peerListener struct {
	net.Listener
	peers peerSet
}

// Go 1.27.1 net/http/server.go and net/netip/netip.go, checked 2026-12-25.
// Filter TCP peers before TLS. TCPAddr can hold IPv4 in mapped form.
func (l peerListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if addr, ok := c.RemoteAddr().(*net.TCPAddr); ok && l.peers[addr.AddrPort().Addr().Unmap()] {
			return c, nil
		}
		c.Close()
	}
}

func (o launchOptions) serve(server *http.Server, cert, key string) error {
	if o.direct == "" {
		return server.ListenAndServeTLS(cert, key)
	}
	peers, err := loadPeers("/etc/iglo-direct/peers.json")
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", directAddress)
	if err != nil {
		return err
	}
	defer listener.Close()
	log.Printf("direct catalog admitted peers: %d", len(peers))
	return server.ServeTLS(peerListener{listener, peers}, cert, key)
}
