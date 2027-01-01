package tv

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/trial"
)

// NewTrial is for a single isolated host generation. The normal server uses
// New and stays offline for launches. Only the supervisor can accept a peer.
// The caller must provision the matching profile, emulator and immutable
// library before offering the lease.
func NewTrial(c *Catalog, tokens map[string]string, lease *trial.Lease) (*Service, error) {
	if c == nil || lease == nil || len(tokens) != 1 {
		return nil, runner.ErrHost
	}
	for device := range tokens {
		if !lease.BoundTo(device, c.root.Name()) {
			return nil, runner.ErrHost
		}
	}
	s, err := New(c, tokens)
	if err != nil {
		return nil, err
	}
	s.host = &trialBackend{catalog: &s.catalog, lease: lease}
	return s, nil
}

// LaunchBroker keeps local paths and game selection on the host. The
// authenticated catalog supplies the device name from its token map.
type LaunchBroker interface {
	Prepare(ctx context.Context, device, requestID, gameID string, autoSave bool, checkpointID ...string) (string, error)
	CancelContext(ctx context.Context, device, reservation string) error
}

// NewBrokered explicitly enables the host supervisor for one TV.
func NewBrokered(c *Catalog, tokens map[string]string, client LaunchBroker) (*Service, error) {
	if c == nil || client == nil || len(tokens) != 1 {
		return nil, runner.ErrHost
	}
	for device := range tokens {
		if !requestID.MatchString(device) {
			return nil, runner.ErrHost
		}
	}
	s, err := New(c, tokens)
	if err != nil {
		return nil, err
	}
	s.host = &trialBackend{catalog: &s.catalog, broker: client}
	s.checkpointRoutes(client)
	s.eventRoutes(client)
	s.recentRoutes(client)
	s.versions, _ = client.(versionBroker)
	return s, nil
}

type trialBackend struct {
	catalog *atomic.Pointer[Catalog]
	lease   *trial.Lease
	broker  LaunchBroker
}

func (h *trialBackend) cancel(ctx context.Context, device, id string) error {
	if h.broker != nil {
		return h.broker.CancelContext(ctx, device, id)
	}
	h.lease.Cancel(device, id)
	return nil
}

func (h *trialBackend) prepare(ctx context.Context, device string, req request) (launch, string) {
	c := h.catalog.Load()
	selected, err := c.Selection(req.Game)
	if errors.Is(err, runner.ErrMissing) {
		return launch{}, "game_missing"
	}
	if err != nil {
		return launch{}, "unsupported_console"
	}
	if selected.CoreFile() == runner.AzaharCore {
		if req.Checkpoint != "" {
			return launch{}, "checkpoints_unavailable"
		}
		if req.Save != "" {
			return launch{}, "save_missing"
		}
		req.AutoSave = false
	}
	var id string
	if h.broker != nil {
		if req.AutoSave && selected.CoreFile() == "" {
			return launch{}, "checkpoints_unavailable"
		}
		var boot []string
		if req.Checkpoint != "" {
			boot = []string{req.Checkpoint}
		}
		if req.Save != "" {
			boot = append(boot, req.Save)
		}
		id, err = h.broker.Prepare(ctx, device, req.ID, req.Game, req.AutoSave, boot...)
	} else {
		if req.AutoSave {
			return launch{}, "unsupported_console"
		}
		if !h.lease.BoundTo(device, c.root.Name()) {
			return launch{}, "host_offline"
		}
		id, err = h.lease.Prepare(device, req.ID, selected)
		if err == nil && !h.lease.Ready(ctx, id) {
			return launch{}, "host_offline"
		}
	}
	switch {
	case err == nil:
		return launch{id, "Iglo game session"}, ""
	case errors.Is(err, runner.ErrCore):
		return launch{}, "core_missing"
	default:
		return launch{}, checkpointCode(err)
	}
}

var ErrUnsupportedConsole = errors.New("unsupported console")

// Selection resolves only opaque IDs from the current catalog. It never
// treats a request field as an executable path or as a ROM name.
func (c *Catalog) Selection(id string) (runner.Game, error) {
	g, ok := c.byID[id]
	if !ok {
		return "", runner.ErrMissing
	}
	selected := runner.Game(g.rom)
	if !selected.Supported() {
		return "", ErrUnsupportedConsole
	}
	if !selected.Valid(c.root.Name()) {
		return "", runner.ErrMissing
	}
	return selected, nil
}
