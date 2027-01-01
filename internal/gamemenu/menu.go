// Package gamemenu presents controls over the paused game.
package gamemenu

import (
	"context"
	"errors"
	"image"
	"log"
	"strings"
	"time"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
	"github.com/NickBevers/iglo-games/internal/gamepad"
	"github.com/NickBevers/iglo-games/internal/overlay"
)

type Session interface {
	HasCheckpoints() bool
	Resume(context.Context) error
	SetPaused(context.Context, bool) (bool, error)
	List(context.Context) ([]checkpoint.Entry, error)
	Save(context.Context, string) (checkpoint.Entry, error)
	Load(context.Context, string) error
}

type screen int

const (
	home screen = iota
	keyboard
	list
	load
	quit
)

func (m *menu) choices() []string {
	if m.session.HasCheckpoints() {
		return []string{"Resume", "Save checkpoint", "Load checkpoint", "Quit game"}
	}
	return []string{"Resume", "Quit game"}
}

type menu struct {
	cache                     renderCache
	ctx                       context.Context
	session                   Session
	stop                      context.CancelFunc
	window                    *overlay.Window
	view                      screen
	focus, index              int
	entries                   []checkpoint.Entry
	name, defaultName, notice string
	quitting, play            bool
	calledSession             bool
}

func Run(ctx context.Context, s Session, stop context.CancelFunc) {
	if err := overlay.Probe(ctx); err != nil {
		log.Printf("Game menu unavailable. %v", err)
		return
	}
	gamepad.Run(ctx, &menu{ctx: ctx, session: s, stop: stop})
}

func (m *menu) Open() error {
	*m = menu{ctx: m.ctx, session: m.session, stop: m.stop}
	if _, err := m.session.SetPaused(m.ctx, true); err != nil {
		m.resume()
		return err
	}
	w, err := overlay.Show(m.ctx, m.draw)
	if err != nil {
		m.resume()
		return err
	}
	m.window = w
	return nil
}

func (m *menu) resume() {
	for m.ctx.Err() == nil {
		var err error
		if m.play {
			err = m.session.Resume(m.ctx)
		} else {
			_, err = m.session.SetPaused(m.ctx, false)
		}
		if err == nil {
			return
		}
		select {
		case <-m.ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func (m *menu) Close() {
	w := m.window
	m.window = nil
	m.cache = renderCache{}
	w.Close()
	if m.quitting {
		m.stop()
		return
	}
	m.resume()
}

func (m *menu) Disconnected(lost bool) error {
	m.notice = ""
	if lost {
		m.notice = "Controller disconnected. Connect one to continue."
	}
	return m.window.Draw(m.draw)
}

func (m *menu) Poll() error { return m.window.Poll(m.draw) }
func (m *menu) Press(a gamepad.Action) (bool, bool) {
	if m.act(a, time.Now()) {
		return true, m.calledSession
	}
	if err := m.window.Draw(m.draw); err != nil {
		log.Printf("Game menu closed. %v", err)
		return true, m.calledSession
	}
	return false, m.calledSession
}

func (m *menu) back() bool {
	switch m.view {
	case home:
		m.play = true
		return true
	case keyboard:
		m.view, m.focus = home, 1
	case list:
		m.view, m.focus = home, 2
	case load:
		m.view, m.focus = list, m.index
	case quit:
		m.view, m.focus = home, len(m.choices())-1
	}
	return false
}

func (m *menu) act(a gamepad.Action, now time.Time) bool {
	m.calledSession = false
	m.notice = ""
	if a == gamepad.Back {
		return m.back()
	}
	if m.view == keyboard {
		return m.typeKey(a)
	}
	if a != gamepad.Choose {
		count := 2
		if m.view == home {
			count = len(m.choices())
		} else if m.view == list {
			count = len(m.entries)
		}
		if a == gamepad.Up {
			m.focus = max(0, m.focus-1)
		}
		if a == gamepad.Down && m.focus+1 < count {
			m.focus++
		}
		return false
	}
	switch m.view {
	case home:
		switch m.focus {
		case 0:
			m.play = true
			return true
		case len(m.choices()) - 1:
			m.view, m.focus = quit, 0
		case 1:
			m.view, m.focus, m.defaultName = keyboard, submit, now.Local().Format("15:04")
			m.name = ""
		case 2:
			m.calledSession = true
			entries, err := m.session.List(m.ctx)
			if err != nil {
				m.notice = "Could not find your checkpoints."
				break
			}
			m.entries = entries
			m.view, m.focus = list, 0
		}
	case list:
		if len(m.entries) > 0 {
			m.index = m.focus
			m.view, m.focus = load, 0
		}
	case load, quit:
		if m.focus == 0 {
			return m.back()
		}
		if m.view == quit {
			m.quitting = true
			return true
		}
		m.calledSession = true
		if err := m.session.Load(m.ctx, m.entries[m.index].ID); err != nil {
			m.focus = 0
			m.notice = problem(err, "Could not load this checkpoint.")
			return false
		}
		m.view, m.focus = home, 0
		m.play = true
		return true
	}
	return false
}

func problem(err error, fallback string) string {
	switch {
	case errors.Is(err, checkpoint.ErrSpace):
		return "There is not enough space."
	case errors.Is(err, checkpoint.ErrCore):
		return "This checkpoint needs a different emulator version."
	case errors.Is(err, checkpoint.ErrMissing):
		return "This checkpoint is no longer available."
	case errors.Is(err, checkpoint.ErrLimit):
		return "Delete a checkpoint on the TV first."
	}
	return fallback
}

var keys = []string{
	"A", "B", "C", "D", "E", "F", "G", "H", "I",
	"J", "K", "L", "M", "N", "O", "P", "Q", "R",
	"S", "T", "U", "V", "W", "X", "Y", "Z",
	"1", "2", "3", "4", "5", "6", "7", "8", "9", "0",
	"Space", "Delete", "Save",
}

const submit = 38

var starts = []int{0, 9, 18, 26, 36, 39}

func keyRect(i int) image.Rectangle {
	row := 0
	for i >= starts[row+1] {
		row++
	}
	count := starts[row+1] - starts[row]
	pitch := 1000 / count
	x := 60 + (i-starts[row])*pitch
	y := 230 + row*90
	return image.Rect(x, y, x+pitch-10, y+78)
}

func (m *menu) typeKey(a gamepad.Action) bool {
	i := m.focus
	r := keyRect(i)
	switch a {
	case gamepad.Left, gamepad.Right:
		j := i + 1
		if a == gamepad.Left {
			j = i - 1
		}
		if j >= 0 && j < len(keys) && keyRect(j).Min.Y == r.Min.Y {
			m.focus = j
		}
	case gamepad.Up, gamepad.Down:
		y := r.Min.Y + 90
		if a == gamepad.Up {
			y = r.Min.Y - 90
		}
		best := 2000
		for j := range keys {
			b := keyRect(j)
			d := b.Min.X + b.Max.X - r.Min.X - r.Max.X
			if b.Min.Y == y && max(d, -d) < best {
				best = max(d, -d)
				m.focus = j
			}
		}
	case gamepad.Choose:
		switch keys[i] {
		case "Save":
			name := strings.TrimSpace(m.name)
			if name == "" {
				name = m.defaultName
			}
			m.calledSession = true
			if _, err := m.session.Save(m.ctx, name); err != nil {
				m.notice = problem(err, "Could not save a checkpoint.")
				break
			}
			m.view, m.focus, m.notice = home, 0, "Checkpoint saved."
		case "Delete":
			if len(m.name) > 0 {
				m.name = m.name[:len(m.name)-1]
			}
		default:
			if len(m.name) >= 40 {
				m.notice = "Use up to 40 characters."
				break
			}
			key := keys[i]
			if key == "Space" {
				key = " "
			}
			m.name += key
		}
	}
	return false
}
