package broker

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/NickBevers/iglo-games/internal/events"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/trial"
)

type eventHost interface {
	Event(string, events.Request) (any, error)
}

func eventLimit(verb string) int {
	switch verb {
	case "events":
		return events.ListLimit
	case "preview", "apply":
		return events.PreviewLimit
	case "backups":
		return events.BackupLimit
	default:
		return maxReply
	}
}

func eventReply(h Handler, f []string) string {
	if len(f) < 3 || len(f) > 5 || f[len(f)-1] == "" {
		return "invalid_request"
	}
	q := events.Request{Verb: f[0], Game: f[2]}
	if len(f) >= 4 {
		q.ID = f[3]
	}
	if len(f) == 5 {
		q.Digest = f[4]
	}
	if !q.Valid() {
		return "invalid_request"
	}
	host, ok := h.(eventHost)
	if !ok {
		return "events_unavailable"
	}
	out, err := host.Event(f[1], q)
	if err != nil {
		return errorCode(err)
	}
	if q.Verb == "restore" {
		return "ok"
	}
	raw, err := json.Marshal(out)
	if err != nil || len(raw)+3 > eventLimit(q.Verb) {
		return "host_offline"
	}
	return "ok " + string(raw)
}

func eventError(reply string) error {
	if reply == "invalid_request" || reply == "unsupported" {
		return events.ErrUnavailable
	}
	return replyError(reply)
}

func (c *Client) Event(ctx context.Context, device string, q events.Request) (any, error) {
	if !token.MatchString(device) {
		return nil, runner.ErrHost
	}
	if !q.Valid() {
		return nil, trial.ErrRequest
	}
	request := q.Verb + " " + device + " " + q.Game
	if q.ID != "" {
		request += " " + q.ID
	}
	if q.Digest != "" {
		request += " " + q.Digest
	}
	reply := c.call(ctx, request)
	var out any
	switch q.Verb {
	case "events":
		out = new(events.List)
	case "preview":
		out = new(events.Preview)
	case "apply":
		out = new(events.Applied)
	case "backups":
		out = new(events.Backups)
	case "restore":
		if reply == "ok" {
			return nil, nil
		}
	}
	if raw, ok := strings.CutPrefix(reply, "ok "); ok && out != nil && json.Unmarshal([]byte(raw), out) == nil {
		return out, nil
	}
	return nil, eventError(reply)
}
