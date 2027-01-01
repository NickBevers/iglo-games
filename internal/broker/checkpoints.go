package broker

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
	"github.com/NickBevers/iglo-games/internal/events"
	"github.com/NickBevers/iglo-games/internal/history"
	"github.com/NickBevers/iglo-games/internal/pokemongift"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/savefile"
	"github.com/NickBevers/iglo-games/internal/trial"
)

// Allow 50 manual entries, 10 recent saves, 24 hours and 10 undo saves.
// Each name has at most 40 characters, each at most six JSON bytes.
const maxListReply = 5 + (50+10+24+10)*(200+40*6)

type Checkpoint struct {
	ID         string          `json:"id"`
	Kind       checkpoint.Kind `json:"kind"`
	Name       string          `json:"name"`
	Created    time.Time       `json:"created_at"`
	Compatible bool            `json:"compatible"`
}

type controls interface {
	Checkpoints(device, game string) ([]Checkpoint, error)
	DeleteCheckpoint(device, game, id string) error
	SaveCheckpoint(ctx context.Context, device, launch, name string) (Checkpoint, error)
	LoadCheckpoint(ctx context.Context, device, launch, id string) error
	Pause(ctx context.Context, device, launch string, paused bool) (bool, error)
}

type variantControls interface {
	CheckpointsFor(device, game, save string) ([]Checkpoint, error)
	DeleteCheckpointFor(device, game, id, save string) error
}

var publicErrors = []error{
	runner.ErrMissing, runner.ErrCore, runner.ErrBIOS, runner.ErrBusy, trial.ErrLaunch, trial.ErrUnavailable, trial.ErrRequest,
	checkpoint.ErrMissing, checkpoint.ErrCore, checkpoint.ErrSpace, checkpoint.ErrLimit, checkpoint.ErrName,
	events.ErrMissing, events.ErrUnavailable, events.ErrPC, events.ErrPocket, events.ErrWaiting, events.ErrNormal, pokemongift.ErrApplied, pokemongift.ErrSlotsFull, pokemongift.ErrUnsupported,
	savefile.ErrMissing, savefile.ErrBackup, savefile.ErrChanged, savefile.ErrUnsupported,
}

func errorCode(err error) string { return PublicCode(err) }

func PublicCode(err error) string {
	for _, e := range publicErrors {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return "host_offline"
}

func replyError(reply string) error {
	if reply == "invalid_request" || reply == "unsupported" {
		return trial.ErrUnavailable
	}
	for _, err := range publicErrors {
		if err.Error() == reply {
			return err
		}
	}
	return runner.ErrHost
}

func cleanName(name string) (string, error) {
	if !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.ContainsAny(name, "\u2028\u2029") {
		return "", checkpoint.ErrName
	}
	name = strings.TrimSpace(name)
	if len(name) > 120 || utf8.RuneCountInString(name) > 40 {
		return "", checkpoint.ErrName
	}
	return name, nil
}

func checkpointReply(ctx context.Context, h Handler, f []string) string {
	variant := len(f) == 4 && f[0] == "checkpoints" && f[3] == "event" || len(f) == 5 && f[0] == "delete" && f[4] == "event"
	variants, ok := h.(variantControls)
	if variant {
		if !ok {
			return "events_unavailable"
		}
		f = f[:len(f)-1]
	}
	if len(f) < 3 || len(f) > 4 {
		return "invalid_request"
	}
	device, id := f[1], f[2]
	host, ok := h.(controls)
	if !ok {
		return "checkpoints_unavailable"
	}
	var value any
	var err error
	limit := maxReply
	switch f[0] {
	case "checkpoints":
		if len(f) != 3 || !history.ValidID(id) {
			return "invalid_request"
		}
		if variant {
			value, err = variants.CheckpointsFor(device, id, "event")
		} else {
			value, err = host.Checkpoints(device, id)
		}
		limit = maxListReply
	case "delete":
		if len(f) != 4 || !history.ValidID(id) || !trial.ValidCheckpoint(f[3]) {
			return "invalid_request"
		}
		if variant {
			err = variants.DeleteCheckpointFor(device, id, f[3], "event")
		} else {
			err = host.DeleteCheckpoint(device, id, f[3])
		}
	case "load":
		if len(f) != 4 || !reservation.MatchString(id) || !trial.ValidCheckpoint(f[3]) {
			return "invalid_request"
		}
		err = host.LoadCheckpoint(ctx, device, id, f[3])
	case "pause":
		if len(f) != 4 || !reservation.MatchString(id) || f[3] != "true" && f[3] != "false" {
			return "invalid_request"
		}
		value, err = host.Pause(ctx, device, id, f[3] == "true")
	case "save":
		if !reservation.MatchString(id) {
			return "invalid_request"
		}
		var name string
		if len(f) == 4 {
			data, e := base64.RawURLEncoding.Strict().DecodeString(f[3])
			if e != nil || len(data) == 0 || len(data) > 120 || strings.ContainsAny(f[3], "\r\n") {
				return "invalid_request"
			}
			name, err = cleanName(string(data))
			if err != nil {
				return errorCode(err)
			}
		}
		value, err = host.SaveCheckpoint(ctx, device, id, name)
	}
	if err != nil {
		return errorCode(err)
	}
	if value == nil {
		return "ok"
	}
	b, err := json.Marshal(value)
	if err != nil || len(b)+3 > limit {
		return "host_offline"
	}
	return "ok " + string(b)
}

func (c *Client) control(ctx context.Context, verb, device, id, arg string, out any, variant ...string) error {
	if !token.MatchString(device) {
		return runner.ErrHost
	}
	if verb == "checkpoints" || verb == "delete" {
		if !history.ValidID(id) {
			return runner.ErrMissing
		}
	} else if !reservation.MatchString(id) {
		return trial.ErrLaunch
	}
	if (verb == "delete" || verb == "load") && !trial.ValidCheckpoint(arg) {
		return trial.ErrRequest
	}
	request := verb + " " + device + " " + id
	if arg != "" {
		request += " " + arg
	}
	if len(variant) > 0 {
		if len(variant) != 1 || variant[0] != "event" {
			return trial.ErrRequest
		}
		request += " event"
	}
	reply := c.call(ctx, request)
	if (out == nil || verb == "pause") && reply == "ok" {
		return nil
	}
	if body, ok := strings.CutPrefix(reply, "ok "); ok && out != nil && json.Unmarshal([]byte(body), out) == nil {
		return nil
	}
	if len(variant) > 0 {
		return eventError(reply)
	}
	return replyError(reply)
}

func (c *Client) Checkpoints(ctx context.Context, device, game string) ([]Checkpoint, error) {
	var list []Checkpoint
	err := c.control(ctx, "checkpoints", device, game, "", &list)
	return list, err
}

func (c *Client) DeleteCheckpoint(ctx context.Context, device, game, id string) error {
	return c.control(ctx, "delete", device, game, id, nil)
}

func (c *Client) SaveCheckpoint(ctx context.Context, device, launch, name string) (Checkpoint, error) {
	var entry Checkpoint
	name, err := cleanName(name)
	if err != nil {
		return entry, err
	}
	err = c.control(ctx, "save", device, launch, base64.RawURLEncoding.EncodeToString([]byte(name)), &entry)
	return entry, err
}

func (c *Client) LoadCheckpoint(ctx context.Context, device, launch, id string) error {
	return c.control(ctx, "load", device, launch, id, nil)
}

func (c *Client) Pause(ctx context.Context, device, launch string, paused bool) (bool, error) {
	err := c.control(ctx, "pause", device, launch, strconv.FormatBool(paused), &paused)
	return paused, err
}

func (c *Client) CheckpointsFor(ctx context.Context, device, game, save string) ([]Checkpoint, error) {
	var list []Checkpoint
	err := c.control(ctx, "checkpoints", device, game, "", &list, save)
	return list, err
}

func (c *Client) DeleteCheckpointFor(ctx context.Context, device, game, id, save string) error {
	return c.control(ctx, "delete", device, game, id, nil, save)
}
