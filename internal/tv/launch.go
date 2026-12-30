package tv

import (
	"context"
	"crypto/rand"
	"path"
	"strings"
	"sync"
	"time"
)

type launch struct {
	ID  string `json:"id"`
	App string `json:"app"`
}
type request struct {
	Game       string `json:"game_id"`
	ID         string `json:"request_id"`
	Save       string `json:"save,omitempty"`
	Checkpoint string `json:"checkpoint_id,omitempty"`
	AutoSave   bool   `json:"auto_save,omitempty"`
}

type reservation struct {
	launch
	request request
	device  string
	expires time.Time
	running bool
}

// This local state machine is for adapter tests. It cannot arbitrate with
// Retro games or authenticate a Wolf session on its own.
type launches struct {
	mu     sync.Mutex
	now    func() time.Time
	active *reservation
	recent map[[2]string]time.Time
}

func (l *launches) prepare(_ context.Context, device string, r request) (launch, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if a := l.active; a != nil && (a.running || now.Before(a.expires)) {
		if a.device == device && a.request == r {
			return a.launch, ""
		}
		return launch{}, "session_busy"
	}
	key := [2]string{device, r.ID}
	if l.recent == nil {
		l.recent = make(map[[2]string]time.Time)
	}
	for k, t := range l.recent {
		if !now.Before(t) {
			delete(l.recent, k)
		}
	}
	if _, ok := l.recent[key]; ok || len(l.recent) >= 1024 {
		return launch{}, "session_busy"
	}
	l.recent[key] = now.Add(5 * time.Minute)
	out := launch{rand.Text(), "Iglo game session"}
	l.active = &reservation{out, r, device, now.Add(30 * time.Second), false}
	return out, ""
}

func (l *launches) cancel(_ context.Context, device, id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.active; a != nil && a.device == device && a.ID == id && !a.running {
		l.active = nil
	}
	return nil
}

// claim has no HTTP route. The caller must independently verify the paired
// device, session and exclusive access to the profile before calling it.
func (l *launches) claim(device, id string, c *Catalog) (game, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.active
	if a == nil || a.device != device || a.ID != id || a.running || !l.now().Before(a.expires) {
		return game{}, false
	}
	g, code := c.gba(a.request.Game)
	if code != "" {
		l.active = nil
		return game{}, false
	}
	a.running = true
	return g, true
}
func (l *launches) finished(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.active; a != nil && a.running && a.ID == id {
		l.active = nil
	}
}
func (c *Catalog) gba(id string) (game, string) {
	g, ok := c.byID[id]
	if !ok {
		return game{}, "game_missing"
	}
	if g.System != "gba" || !strings.EqualFold(path.Ext(g.rom), ".gba") {
		return game{}, "unsupported_console"
	}
	info, err := c.root.Lstat(g.rom)
	if err != nil || !info.Mode().IsRegular() {
		return game{}, "game_missing"
	}
	return g, ""
}
