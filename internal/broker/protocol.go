// Package broker connects the unprivileged TV catalog to the host supervisor.
// Each unixpacket connection carries one request and one reply. The only
// text supplied by players is a name encoded with base64url.
package broker

import (
	"context"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/NickBevers/iglo-games/internal/history"
	"github.com/NickBevers/iglo-games/internal/trial"
)

const (
	maxPacket = len("save   ") + 128 + 128 + 160
	maxReply  = 2 + history.Limit*(44+len(":event"))
	timeout   = 18 * time.Second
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
	Prepare(ctx context.Context, device, requestID, gameID string, autoSave bool, checkpointID ...string) (string, error)
	Cancel(device, reservation string)
}

func packet(conn *net.UnixConn, limit int) string {
	// The extra byte distinguishes a truncated packet from a valid one.
	data := make([]byte, limit+1)
	n, err := conn.Read(data)
	if err != nil || n > limit {
		return ""
	}
	return string(data[:n])
}

func dispatch(ctx context.Context, host Handler, request string) string {
	return dispatchRequest(ctx, host, request, false)
}

func dispatchRequest(ctx context.Context, host Handler, request string, busy bool) string {
	fields := strings.Split(request, " ")
	if ctx.Err() != nil || len(request) > maxVersionPacket || len(fields) < 2 || !token.MatchString(fields[1]) {
		return "invalid_request"
	}
	device := fields[1]
	switch fields[0] {
	case "versions", "choose", "forget":
		return versionReply(host, fields[0], device, fields[2:], busy)
	case "recent":
		if len(fields) != 2 {
			return "invalid_request"
		}
		return recentReply(host, device)
	case "remove_recent":
		if len(fields) != 3 {
			return "invalid_request"
		}
		return removeRecentReply(host, device, fields[2])
	case "cancel":
		if len(fields) != 3 || !reservation.MatchString(fields[2]) {
			return "invalid_request"
		}
		host.Cancel(device, fields[2])
		return "ok"
	case "prepare":
		if len(fields) < 4 || len(fields) > 7 || !token.MatchString(fields[2]) || !history.ValidID(fields[3]) {
			return "invalid_request"
		}
		boot := fields[4:]
		autoSave := len(boot) > 0 && boot[0] == "autosave"
		if autoSave {
			boot = boot[1:]
		}
		if _, _, err := trial.LaunchOptions(autoSave, boot); err != nil {
			return "invalid_request"
		}
		id, err := host.Prepare(ctx, device, fields[2], fields[3], autoSave, boot...)
		if err == nil && reservation.MatchString(id) {
			return "ok " + id
		}
		return errorCode(err)
	case "events", "preview", "apply", "backups", "restore":
		return eventReply(host, fields)
	case "checkpoints", "delete", "load", "save", "pause":
		return checkpointReply(ctx, host, fields)
	default:
		return "invalid_request"
	}
}
