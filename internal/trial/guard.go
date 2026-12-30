package trial

import (
	"context"
	"os"
	"path/filepath"

	"github.com/NickBevers/iglo-games/internal/runner"
)

// The profile parent must be persistent, host owned and outside the binds
// visible to the runner. A crash or uncertain cleanup leaves the guard in
// place. This protects direct launches only. Retro games has its own home.
func guardProfile(r Run) error {
	dir := r.Profile + ".admission"
	if err := os.Mkdir(dir, 0700); os.IsExist(err) {
		return runner.ErrBusy
	} else if err != nil {
		return runner.ErrHost
	}
	if os.Mkdir(filepath.Join(dir, filepath.Base(r.RunDir)), 0700) != nil {
		return runner.ErrHost
	}
	return nil
}

// Retire requires a dedicated Wolf container created for this generation
// after preparation. The host must
// have closed external admission and reconciled any other runners first.
// An unconfirmed run requires manual reconciliation, even after restart.
func (l *Lease) Retire(ctx context.Context, socket, wolfID, wolfImageID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.run
	if !l.claimed || !l.spent || l.conflict || l.retired || r.ContainerID == wolfID || !validImage(wolfImageID) {
		return runner.ErrHost
	}
	if !r.wolfExited(ctx, socket, wolfID, wolfImageID) || !r.Exited(ctx, socket) || ctx.Err() != nil {
		return runner.ErrHost
	}
	return l.clear()
}

func (r Run) wolfExited(ctx context.Context, socket, wolfID, wolfImageID string) bool {
	c, ok := inspectContainer(ctx, socket, wolfID)
	generation := filepath.Base(r.RunDir)
	if !ok || c.Name != "/iglo_wolf_"+generation || c.Image != wolfImageID || c.RestartCount == nil || *c.RestartCount != 0 ||
		c.Created.IsZero() || !c.State.StartedAt.After(r.Prepared) || c.State.StartedAt.Before(c.Created) || !c.State.StartedAt.Before(r.Expires) ||
		!c.stopped() || ctx.Err() != nil {
		return false
	}
	return true
}

// clear requires the lease lock and verified teardown.
func (l *Lease) clear() error {
	if l.Cleanup != nil && l.Cleanup(l.run.ContainerID) != nil {
		return runner.ErrHost
	}
	generation := filepath.Base(l.run.RunDir)
	dir := l.run.Profile + ".admission"
	if os.Remove(filepath.Join(dir, generation)) != nil || os.Remove(dir) != nil {
		return runner.ErrHost
	}
	l.disconnect()
	l.retired = true
	return nil
}

func (c inspection) stopped() bool {
	s := c.State
	return s.Status == "exited" && s.Running != nil && !*s.Running && s.Pid != nil && *s.Pid == 0 &&
		s.Restarting != nil && !*s.Restarting && s.Dead != nil && !*s.Dead && s.Paused != nil && !*s.Paused &&
		!s.FinishedAt.Before(s.StartedAt)
}
