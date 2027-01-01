package tv

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"unicode/utf8"

	"github.com/NickBevers/iglo-games/internal/broker"
	"github.com/NickBevers/iglo-games/internal/trial"
)

type checkpointBroker interface {
	Checkpoints(context.Context, string, string) ([]broker.Checkpoint, error)
	DeleteCheckpoint(context.Context, string, string, string) error
	SaveCheckpoint(context.Context, string, string, string) (broker.Checkpoint, error)
	LoadCheckpoint(context.Context, string, string, string) error
	Pause(context.Context, string, string, bool) (bool, error)
}

// Accept one object. Reject duplicate fields, null and trailing data.
func body(w http.ResponseWriter, r *http.Request, optional bool, fields map[string]any) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2048))
	if err != nil || !utf8.Valid(data) {
		return false
	}
	if len(data) == 0 {
		return optional
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] == nil {
			return false
		}
		var raw json.RawMessage
		if d.Decode(&raw) != nil || string(raw) == "null" || json.Unmarshal(raw, fields[name]) != nil {
			return false
		}
		delete(fields, name)
	}
	tok, err := d.Token()
	return err == nil && tok == json.Delim('}') && d.Decode(new(any)) == io.EOF
}

func checkpointCode(err error) string {
	return broker.PublicCode(err)
}

func launchError(w http.ResponseWriter, code string) {
	switch code {
	case "disk_full":
		fail(w, http.StatusInsufficientStorage, code)
	case "invalid_request", "invalid_name":
		fail(w, 400, code)
	case "save_missing", "event_missing", "backup_missing", "game_missing", "launch_missing", "checkpoint_missing":
		fail(w, 404, code)
	case "event_applied", "gift_slots_full", "pc_full", "key_items_full", "gift_waiting", "save_first", "save_changed", "session_busy", "core_mismatch", "checkpoint_limit":
		fail(w, 409, code)
	case "save_unsupported", "events_unavailable", "unsupported_console", "core_missing", "fds_bios_missing_or_invalid", "checkpoints_unavailable":
		fail(w, 422, code)
	default:
		fail(w, 503, "host_offline")
	}
}

type variantBroker interface {
	CheckpointsFor(context.Context, string, string, string) ([]broker.Checkpoint, error)
	DeleteCheckpointFor(context.Context, string, string, string, string) error
}

func (s *Service) checkpointRoutes(client LaunchBroker) {
	variants, _ := client.(variantBroker)
	c, _ := client.(checkpointBroker)
	route := func(pattern string, handler func(http.ResponseWriter, *http.Request, string, string) error) {
		s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if c == nil {
				fail(w, 422, "checkpoints_unavailable")
				return
			}
			if r.URL.RawQuery != "" {
				q, err := url.ParseQuery(r.URL.RawQuery)
				if err != nil || r.Method == "POST" || len(q) != 1 || len(q["save"]) != 1 || q.Get("save") != "event" {
					launchError(w, "invalid_request")
					return
				}
				if variants == nil {
					launchError(w, "events_unavailable")
					return
				}
			}
			if r.Method != "POST" && s.catalog.Load().byID[r.PathValue("id")].System == "3ds" {
				fail(w, 422, "checkpoints_unavailable")
				return
			}
			if r.Method != "POST" && !body(w, r, true, nil) {
				fail(w, 400, "invalid_request")
				return
			}
			if err := handler(w, r, s.device(r), r.PathValue("id")); err != nil {
				launchError(w, checkpointCode(err))
			}
		})
	}
	route("GET "+base+"/games/{id}/checkpoints", func(w http.ResponseWriter, r *http.Request, d, id string) error {
		var list []broker.Checkpoint
		var err error
		if r.URL.RawQuery != "" {
			list, err = variants.CheckpointsFor(r.Context(), d, id, "event")
		} else {
			list, err = c.Checkpoints(r.Context(), d, id)
		}
		if err == nil {
			if list == nil {
				list = []broker.Checkpoint{}
			}
			reply(w, 200, map[string]any{"checkpoints": list})
		}
		return err
	})
	route("DELETE "+base+"/games/{id}/checkpoints/{cid}", func(w http.ResponseWriter, r *http.Request, d, id string) error {
		cid := r.PathValue("cid")
		if !trial.ValidCheckpoint(cid) {
			return trial.ErrRequest
		}
		var err error
		if r.URL.RawQuery != "" {
			err = variants.DeleteCheckpointFor(r.Context(), d, id, cid, "event")
		} else {
			err = c.DeleteCheckpoint(r.Context(), d, id, cid)
		}
		if err != nil {
			return err
		}
		w.WriteHeader(204)
		return nil
	})
	route("POST "+base+"/launches/{id}/checkpoints", func(w http.ResponseWriter, r *http.Request, d, id string) error {
		var name string
		if !body(w, r, true, map[string]any{"name": &name}) {
			return trial.ErrRequest
		}
		entry, err := c.SaveCheckpoint(r.Context(), d, id, name)
		if err == nil {
			reply(w, 201, entry)
		}
		return err
	})
	route("POST "+base+"/launches/{id}/checkpoint-load", func(w http.ResponseWriter, r *http.Request, d, id string) error {
		var cid string
		if !body(w, r, false, map[string]any{"checkpoint_id": &cid}) || !trial.ValidCheckpoint(cid) {
			return trial.ErrRequest
		}
		if err := c.LoadCheckpoint(r.Context(), d, id, cid); err != nil {
			return err
		}
		w.WriteHeader(204)
		return nil
	})
	route("POST "+base+"/launches/{id}/pause", func(w http.ResponseWriter, r *http.Request, d, id string) error {
		paused := true
		if !body(w, r, true, map[string]any{"paused": &paused}) {
			return trial.ErrRequest
		}
		paused, err := c.Pause(r.Context(), d, id, paused)
		if err != nil {
			return err
		}
		reply(w, 200, map[string]bool{"paused": paused})
		return nil
	})
}
