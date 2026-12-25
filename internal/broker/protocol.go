// Package broker connects the unprivileged TV catalog to the host supervisor.
// Each unixpacket connection carries one request and one reply. The only
// fields are a verb and space separated identifiers. No TV token crosses it.
package broker

import (
	"context"
	"errors"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/NickBevers/iglo-games/internal/history"
	"github.com/NickBevers/iglo-games/internal/runner"
)

const (
	maxPacket = 320
	maxReply  = 2 + history.Limit*44
	timeout   = 15 * time.Second
)

var (
	token = regexp.MustCompile(`^[a-zA-Z0-9._~-]{1,128}$`)
	// Lease uses crypto/rand.Text, a base32 string of at least 26 characters.
	reservation = regexp.MustCompile(`^[A-Z2-7]{26,128}$`)
)

// Handler resolves the game again on the trusted side. Prepare must respect
// context cancellation. Cancel releases only the matching TV reservation.
// The dedicated host also allows an orderly exit of its claimed game.
type Handler interface {
	Prepare(ctx context.Context, device, requestID, gameID string, autoSave bool) (string, error)
	Cancel(device, reservation string)
}

func packet(conn *net.UnixConn, limit int) string {
	// The extra byte distinguishes a truncated packet from a valid one.
	var data [maxReply + 1]byte
	n, err := conn.Read(data[:])
	if err != nil || n > limit {
		return ""
	}
	return string(data[:n])
}

func dispatch(ctx context.Context, host Handler, request string) string {
	fields := strings.Split(request, " ")
	if ctx.Err() != nil || len(request) > maxPacket || len(fields) < 2 || !token.MatchString(fields[1]) {
		return "invalid_request"
	}
	device := fields[1]
	switch fields[0] {
	case "recent":
		if len(fields) != 2 {
			return "invalid_request"
		}
		return recentReply(host, device)
	case "cancel":
		if len(fields) != 3 || !reservation.MatchString(fields[2]) {
			return "invalid_request"
		}
		host.Cancel(device, fields[2])
		return "ok"
	case "prepare":
		autoSave := len(fields) == 5 && fields[4] == "autosave"
		if (len(fields) != 4 && !autoSave) || !token.MatchString(fields[2]) || !history.ValidID(fields[3]) {
			return "invalid_request"
		}
		id, err := host.Prepare(ctx, device, fields[2], fields[3], autoSave)
		switch {
		case err == nil && reservation.MatchString(id):
			return "ok " + id
		case errors.Is(err, runner.ErrMissing):
			return "game_missing"
		case errors.Is(err, runner.ErrCore):
			return "core_missing"
		case errors.Is(err, runner.ErrBusy):
			return "session_busy"
		default:
			return "host_offline"
		}
	default:
		return "invalid_request"
	}
}
