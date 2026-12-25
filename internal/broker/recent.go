package broker

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/NickBevers/iglo-games/internal/history"
	"github.com/NickBevers/iglo-games/internal/runner"
)

type recentSource interface {
	Recent(device string) ([]string, error)
}

// Only opaque IDs cross this socket. The public catalog supplies metadata.
func validRecent(ids []string) bool {
	if len(ids) > history.Limit {
		return false
	}
	for _, id := range ids {
		if !history.ValidID(id) {
			return false
		}
	}
	return true
}

func recentReply(host Handler, device string) string {
	h, ok := host.(recentSource)
	if !ok {
		return "unsupported"
	}
	ids, err := h.Recent(device)
	if errors.Is(err, errors.ErrUnsupported) {
		return "unsupported"
	}
	if err != nil || !validRecent(ids) {
		return "host_offline"
	}
	if len(ids) == 0 {
		return "ok"
	}
	return "ok " + strings.Join(ids, " ")
}

func (c *Client) Recent(ctx context.Context, device string) ([]string, error) {
	if !token.MatchString(device) {
		return nil, runner.ErrHost
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	reply := c.call(ctx, "recent "+device)
	switch reply {
	case "unsupported", "invalid_request":
		// Older supervisors do not recognize this verb.
		return nil, errors.ErrUnsupported
	case "ok":
		return nil, nil
	}
	body, ok := strings.CutPrefix(reply, "ok ")
	ids := strings.Split(body, " ")
	if !ok || !validRecent(ids) {
		return nil, runner.ErrHost
	}
	return ids, nil
}
