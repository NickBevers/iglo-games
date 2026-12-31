package broker

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/NickBevers/iglo-games/internal/history"
	"github.com/NickBevers/iglo-games/internal/runner"
)

const maxVersionPacket = len("versions ") + 128 + 44*history.VersionLimit

type SaveTimes struct {
	Save       time.Time `json:"save_at,omitzero"`
	Event      time.Time `json:"event_save_at,omitzero"`
	Manual     time.Time `json:"manual,omitzero"`
	Auto       time.Time `json:"auto,omitzero"`
	Checkpoint time.Time `json:"checkpoint_at,omitzero"`
}

type Versions struct {
	Chosen string      `json:"chosen,omitempty"`
	Times  []SaveTimes `json:"times"`
}

type versionHost interface {
	Choice(device string, ids []string) (Versions, error)
	Versions(device string, ids []string) (Versions, error)
	Choose(device string, ids []string, forget bool) error
}

func (v Versions) valid(ids []string) bool {
	return (v.Chosen == "" || slices.Contains(ids, v.Chosen)) && (v.Times == nil || len(v.Times) == len(ids))
}

func versionReply(host Handler, verb, device string, ids []string, busy bool) string {
	if !history.ValidGroup(ids) {
		return "invalid_request"
	}
	h, ok := host.(versionHost)
	if !ok {
		return "unsupported"
	}
	if verb != "versions" {
		err := h.Choose(device, ids, verb == "forget")
		if errors.Is(err, errors.ErrUnsupported) {
			return "unsupported"
		}
		if err != nil {
			return errorCode(err)
		}
		return "ok"
	}
	read := h.Versions
	if busy {
		read = h.Choice
	}
	v, err := read(device, ids)
	if err != nil || !v.valid(ids) {
		return "host_offline"
	}
	b, err := json.Marshal(v)
	if err != nil || len(b)+3 > maxListReply {
		return "host_offline"
	}
	return "ok " + string(b)
}

func (c *Client) versionCall(ctx context.Context, verb, device string, ids []string) (string, error) {
	if !token.MatchString(device) || !history.ValidGroup(ids) {
		return "", runner.ErrHost
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	reply := c.call(ctx, verb+" "+device+" "+strings.Join(ids, " "))
	if reply == "invalid_request" || reply == "unsupported" {
		return "", errors.ErrUnsupported
	}
	if reply == "ok" || strings.HasPrefix(reply, "ok ") {
		return reply, nil
	}
	return "", replyError(reply)
}

func (c *Client) Versions(ctx context.Context, device string, ids []string) (Versions, error) {
	reply, err := c.versionCall(ctx, "versions", device, ids)
	if err != nil {
		return Versions{}, err
	}
	var v Versions
	if json.Unmarshal([]byte(strings.TrimPrefix(reply, "ok ")), &v) != nil || !v.valid(ids) {
		return Versions{}, runner.ErrHost
	}
	return v, nil
}

func (c *Client) Choose(ctx context.Context, device string, ids []string, forget bool) error {
	verb := "choose"
	if forget {
		verb = "forget"
	}
	reply, err := c.versionCall(ctx, verb, device, ids)
	if err == nil && reply != "ok" {
		return runner.ErrHost
	}
	return err
}
