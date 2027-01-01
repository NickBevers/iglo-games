package trial

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
)

// Lease owns one supervisor generation. Pairing is verified by the host
// before construction. Never share a generation with a second Wolf process.
type Lease struct {
	Checkpoint string
	Save       string
	control    *Control
	// These hooks are set only by the dedicated host before Prepare.
	HandedOff func()
	Release   func(context.Context, string, runner.Game) error
	releasing bool
	// Cleanup is optional and installed by the supervisor before Prepare.
	// It receives the verified runner ID, empty only on an unused admission.
	Cleanup                 func(string) error
	accept                  chan struct{}
	admitted, supervising   bool
	mu                      sync.Mutex
	device                  string
	ready                   chan struct{}
	run                     Run
	listener                *Listener
	request, id             string
	game                    runner.Game
	serving, claimed, spent bool
	conflict, retired       bool
	cancel                  context.CancelFunc
	now                     func() time.Time
}

// NewLease requires a new host owned 32 digit hex directory and a trusted
// template. The host keeps the profile locked across the entire trial.
func NewLease(device string, template Run) (*Lease, error) {
	if device == "" || template.ContainerID != "" || !template.Prepared.IsZero() || !template.Expires.IsZero() || !template.validTemplate() {
		return nil, runner.ErrHost
	}
	info, err := os.Lstat(template.RunDir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, runner.ErrHost
	}
	listener, err := Listen(template.RunDir, int(template.UID))
	if err != nil {
		return nil, err
	}
	if err := guardProfile(template); err != nil {
		listener.Close()
		return nil, err
	}
	template.Runtime = slices.Clone(template.Runtime)
	return &Lease{device: device, run: template, listener: listener, now: time.Now, ready: make(chan struct{})}, nil
}

// BoundTo prevents connecting a different TV or catalog to this listener.
func (l *Lease) BoundTo(device, library string) bool {
	return device == l.device && library == l.run.Library
}

// Wait returns the public reservation and its deadline to the supervisor.
// The TV cannot supply or choose the generation or container ID.
func (l *Lease) Wait(ctx context.Context) (string, time.Time, error) {
	select {
	case <-ctx.Done():
		return "", time.Time{}, ctx.Err()
	case <-l.ready:
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.spent || l.claimed || ctx.Err() != nil || !l.now().Before(l.run.Expires) {
		return "", time.Time{}, runner.ErrHost
	}
	return l.id, l.run.Expires, nil
}

// NewManagedLease waits for Wolf readiness before returning a TV launch.
func NewManagedLease(device string, template Run) (*Lease, error) {
	l, err := NewLease(device, template)
	if err != nil {
		return nil, err
	}
	l.accept = make(chan struct{})
	return l, nil
}

// Ready is bounded by the reservation. An unready host never gives the TV
// an app to start. Local socket tests can use NewLease without a manager.
func (l *Lease) Ready(ctx context.Context, id string) bool {
	l.mu.Lock()
	if id == "" || id != l.id || l.spent || l.claimed || l.releasing {
		l.mu.Unlock()
		return false
	}
	if l.accept == nil {
		l.mu.Unlock()
		return true
	}
	deadline := l.run.Expires
	l.mu.Unlock()
	opening, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	select {
	case <-opening.Done():
		return false
	case <-l.accept:
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.admitted && !l.spent && !l.releasing && opening.Err() == nil && l.now().Before(l.run.Expires)
}

// Prepare accepts a host resolved path, never a path from the TV. A retry
// of the exact request returns the same public reservation ID.
func (l *Lease) Prepare(device, request string, game runner.Game) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.device != device || request == "" || len(request) > 128 {
		return "", runner.ErrHost
	}
	if l.spent || l.claimed {
		return "", runner.ErrBusy
	}
	if l.id != "" {
		if request == l.request && game == l.game && l.now().Before(l.run.Expires) {
			return l.id, nil
		}
		return "", runner.ErrBusy
	}
	if !game.Valid(l.run.Library) {
		return "", runner.ErrMissing
	}
	if err := game.CheckOptionalCore(filepath.Join(l.run.RunDir, "cores")); err != nil {
		return "", err
	}
	if err := game.CheckBIOS(l.run.Library); err != nil {
		return "", err
	}
	if game.CoreFile() == runner.AzaharCore && (l.Save != "" || l.Checkpoint != "" || l.run.AutoSave) {
		return "", ErrUnavailable
	}
	if game.IsFDS() && (l.Save != "" || !slices.Contains(l.run.Runtime, l.run.FDSBind())) {
		return "", runner.ErrHost
	}
	l.game, l.request, l.id = game, request, rand.Text()
	l.run.Prepared = l.now()
	l.run.Expires = l.run.Prepared.Add(30 * time.Second)
	close(l.ready)
	return l.id, nil
}

// Cancel requests orderly release of the matching direct generation.
// Unmanaged test leases cannot revoke a claim already consumed.
func (l *Lease) Cancel(device, id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.device != device || id == "" || l.id != id || l.retired || l.conflict {
		return
	}
	if l.Release != nil && l.admitted {
		l.releasing = true
		return
	}
	if !l.claimed {
		l.close()
	}
}

func (l *Lease) releaseRequested() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Release != nil && l.releasing && l.admitted && !l.conflict && !l.retired
}

// Close ends admission and control. It never signals a running emulator or frees
// its profile. Keep the claim directory in place for reconciliation.
func (l *Lease) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.close()
}

func (l *Lease) close() {
	l.disconnect()
	l.endAdmission()
}

func (l *Lease) endAdmission() {
	if !l.spent && l.id == "" {
		close(l.ready)
	}
	if !l.spent && !l.admitted && l.accept != nil {
		close(l.accept)
	}
	l.spent = true
	if l.cancel != nil {
		l.cancel()
	}
	l.listener.Close()
}

// Created is supplied by the supervisor after authenticating the Wolf
// launch. Generation is the fresh name in its immutable app definition.
type Created struct {
	Generation, ContainerID string
	ClientID                uint64
}

// Serve binds the first creation to the prepared request. Repeated or
// conflicting events close admission. A failed send never reopens a lease.
func (l *Lease) Serve(ctx context.Context, id string, event Created, inspectSocket string) error {
	l.mu.Lock()
	if l.accept != nil && !l.admitted || l.serving || l.spent || id == "" || id != l.id || event.ClientID != l.run.ClientID ||
		event.Generation != filepath.Base(l.run.RunDir) || !objectID.MatchString(event.ContainerID) || !l.now().Before(l.run.Expires) {
		l.conflict = true
		l.close()
		l.mu.Unlock()
		return runner.ErrHost
	}
	l.serving = true
	l.run.ContainerID = event.ContainerID
	run := l.run
	ctx, l.cancel = context.WithCancel(ctx)
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.endAdmission()
	}()
	return l.listener.serveRun(ctx, run, inspectSocket, func() (runner.Game, bool) {
		return l.consume(ctx)
	}, l)
}

func (l *Lease) consume(ctx context.Context) (runner.Game, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.serving || l.claimed || l.spent || ctx.Err() != nil || !l.now().Before(l.run.Expires) || !l.game.Valid(l.run.Library) {
		return "", false
	}
	l.claimed = true
	return l.game, true
}

// RunnerExited is only one part of reconciliation. Missing evidence cannot
// authorize a new generation or release the profile.
func (l *Lease) RunnerExited(ctx context.Context, inspectSocket string) bool {
	l.mu.Lock()
	r, done := l.run, l.spent && l.serving
	l.mu.Unlock()
	return done && r.Exited(ctx, inspectSocket)
}
