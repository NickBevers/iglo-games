package broker

import (
	"context"
	"net"
	"os"
	"strings"
	"time"

	"github.com/NickBevers/iglo-games/internal/history"
	"github.com/NickBevers/iglo-games/internal/runner"
)

type Client struct{ socket string }

// NewClient permits the catalog to start while the supervisor is offline.
func NewClient(socket string) (*Client, error) {
	if os.Geteuid() == 0 || !trustedPath(socket) {
		return nil, runner.ErrHost
	}
	return &Client{socket}, nil
}

func (c *Client) call(ctx context.Context, request string) string {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := new(net.Dialer).DialContext(ctx, "unixpacket", c.socket)
	if err != nil {
		return ""
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	sock := conn.(*net.UnixConn)
	if !peer(sock, 0) || ctx.Err() != nil {
		return ""
	}
	if _, err := sock.Write([]byte(request)); err != nil {
		return ""
	}
	return packet(sock, maxReply)
}

func (c *Client) Prepare(ctx context.Context, device, requestID, gameID string, autoSave bool) (string, error) {
	if !token.MatchString(device) || !token.MatchString(requestID) || !history.ValidID(gameID) {
		return "", runner.ErrHost
	}
	request := "prepare " + device + " " + requestID + " " + gameID
	if autoSave {
		request += " autosave"
	}
	reply := c.call(ctx, request)
	switch reply {
	case "session_busy":
		return "", runner.ErrBusy
	case "game_missing":
		return "", runner.ErrMissing
	case "core_missing":
		return "", runner.ErrCore
	}
	if id, ok := strings.CutPrefix(reply, "ok "); ok && reservation.MatchString(id) {
		return id, nil
	}
	return "", runner.ErrHost
}

func (c *Client) CancelContext(ctx context.Context, device, id string) error {
	if !token.MatchString(device) || !reservation.MatchString(id) {
		return runner.ErrHost
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if c.call(ctx, "cancel "+device+" "+id) != "ok" {
		return runner.ErrHost
	}
	return nil
}
