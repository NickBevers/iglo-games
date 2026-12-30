package trial

import (
	"context"
	"net"

	"github.com/NickBevers/iglo-games/internal/runner"
)

// The synthetic peer has no Wolf container. Keep the real lease and wire format.
func (l *Lease) HandoffForTest(ctx context.Context) error {
	l.mu.Lock()
	l.serving = true
	l.mu.Unlock()
	return l.listener.handoff(ctx, l.run.Library, l.run.AutoSave,
		func(context.Context, *net.UnixConn) bool { return true },
		func() (runner.Game, bool) { return l.consume(ctx) }, l)
}
