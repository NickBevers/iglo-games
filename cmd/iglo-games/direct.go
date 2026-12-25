package main

import (
	"errors"
	"net"
	"net/http"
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

type piListener struct{ net.Listener }

// Go 1.27.1 net/http/server.go ServeTLS, checked 2026-12-21. Filter the
// actual TCP peer before TLS. The TV must still supply its bearer.
func (l piListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if addr, ok := c.RemoteAddr().(*net.TCPAddr); ok && addr.IP.Equal(net.IPv4(192, 168, 0, 100)) {
			return c, nil
		}
		c.Close()
	}
}

func (o launchOptions) serve(server *http.Server, cert, key string) error {
	if o.direct == "" {
		return server.ListenAndServeTLS(cert, key)
	}
	listener, err := net.Listen("tcp4", directAddress)
	if err != nil {
		return err
	}
	defer listener.Close()
	return server.ServeTLS(piListener{listener}, cert, key)
}
