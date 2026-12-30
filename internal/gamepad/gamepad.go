// Package gamepad watches the controller that opened the menu.
package gamepad

import (
	"context"
	"log"
	"time"
)

type Action int

const (
	None Action = iota
	Up
	Down
	Left
	Right
	Choose
	Back
)

const (
	south     = 0x130
	east      = 0x131
	shoulder  = 0x137
	selectKey = 0x13a
)

type keys [96]byte

func (k keys) has(code int) bool { return k[code/8]&(1<<(code%8)) != 0 }
func (k keys) supported() bool   { return k.has(selectKey) && k.has(shoulder) }

type sample struct {
	keys
	x, y    int
	offsets [6]int64
	held    bool
	events  []keyEvent
}

func (s sample) action(vendor int) Action {
	choose, back := south, east
	if vendor == 0x057e {
		choose, back = back, choose
	}
	switch {
	case s.has(back):
		return Back
	case s.has(choose):
		return Choose
	case s.has(0x220) || s.y < 0:
		return Up
	case s.has(0x221) || s.y > 0:
		return Down
	case s.has(0x222) || s.x < 0:
		return Left
	case s.has(0x223) || s.x > 0:
		return Right
	}
	return None
}

type chord struct {
	selectAt, fire time.Time
	r              bool
}

func (c *chord) update(now time.Time, k keys) bool {
	r := k.has(shoulder)
	if !k.has(selectKey) {
		*c = chord{r: r}
		return false
	}
	if c.selectAt.IsZero() {
		c.selectAt = now
	}
	if !r {
		c.fire = time.Time{}
	}
	if r && !c.r && now.Sub(c.selectAt) >= 100*time.Millisecond {
		c.fire = now.Add(150 * time.Millisecond)
	}
	c.r = r
	if c.fire.IsZero() || now.Before(c.fire) {
		return false
	}
	c.fire = time.Time{}
	return true
}

type device interface {
	read() (sample, error)
	grab(bool) error
	close()
}

type pad struct {
	device
	chord
	vendor   int
	since    time.Time
	offsets  [6]int64
	previous keys
}

type Menu interface {
	Open() error
	Poll() error
	Disconnected(bool) error
	Press(Action) bool
	Close()
}

type controller struct {
	menu                      Menu
	now                       func() time.Time
	owner                     *pad
	grabbed, closing, waiting bool
	ignore, repeat            time.Time
	last                      Action
}

func (c *controller) finish() {
	if c.owner == nil && !c.waiting {
		return
	}
	if c.grabbed {
		if err := c.owner.grab(false); err != nil {
			c.owner.close()
		}
	}
	if c.owner != nil {
		c.owner.chord = chord{}
	}
	*c = controller{menu: c.menu, now: c.now}
	c.menu.Close()
}

func (c *controller) step(p *pad, s sample, now time.Time) {
	if c.owner != p && !c.waiting {
		if p.update(now, s.keys) && c.owner == nil {
			if err := c.menu.Open(); err != nil {
				log.Printf("Cannot open game menu. %v", err)
				return
			}
			c.owner = p
			p.since = time.Time{}
			c.ignore = c.now().Add(500 * time.Millisecond)
		}
		return
	}
	if !c.closing && !c.waiting {
		if err := c.menu.Poll(); err != nil {
			log.Printf("Game menu closed. %v", err)
			c.closing = true
		}
	}
	if c.closing || !c.grabbed {
		if !p.rest(s, now) {
			return
		}
		// Poll may have redrawn the menu. Check again at the handoff.
		current, err := p.read()
		if err != nil || !p.rest(current, now) {
			return
		}
		if c.closing {
			c.finish()
			return
		}
		if err := p.grab(true); err != nil {
			if c.waiting {
				return
			}
			log.Printf("Cannot grab game controller. %v", err)
			c.finish()
			return
		}
		c.grabbed = true
		if c.waiting {
			c.owner, c.waiting, c.last = p, false, None
			c.ignore = time.Time{}
			if c.menu.Disconnected(false) != nil {
				c.finish()
			}
		}
		p.previous = keys{}
		p.since = time.Time{}
		return
	}
	// Ignore a steady worn stick until it moves.
	if p.offsets[0] != 0 && p.offsets[0] == s.offsets[0] && !s.held {
		s.x = 0
	} else {
		p.offsets[0] = 0
	}
	if p.offsets[1] != 0 && p.offsets[1] == s.offsets[1] && !s.held {
		s.y = 0
	} else {
		p.offsets[1] = 0
	}
	for _, e := range s.events {
		if e.down {
			p.previous[e.code/8] |= 1 << (e.code % 8)
		} else {
			p.previous[e.code/8] &^= 1 << (e.code % 8)
		}
		c.input(sample{keys: p.previous, x: s.x, y: s.y}.action(p.vendor), now)
		if c.closing {
			return
		}
	}
	p.previous = s.keys
	c.input(s.action(p.vendor), now)
}

func (c *controller) input(a Action, now time.Time) {
	if now.Before(c.ignore) {
		c.last = a
		c.repeat = c.ignore.Add(350 * time.Millisecond)
		return
	}
	if a != c.last {
		c.last = a
		c.repeat = now.Add(350 * time.Millisecond)
	} else if a == None || a >= Choose || now.Before(c.repeat) {
		return
	} else {
		c.repeat = now.Add(100 * time.Millisecond)
	}
	if a != None {
		c.closing = c.menu.Press(a)
	}
}

func (c *controller) remove(p *pad) {
	p.close()
	if c.owner == p {
		c.grabbed = false
		if c.closing {
			c.finish()
			return
		}
		c.owner, c.waiting = nil, true
		if c.menu.Disconnected(true) != nil {
			c.finish()
		}
	}
}

func Run(ctx context.Context, m Menu) {
	pads := map[string]*pad{}
	c := controller{menu: m, now: time.Now}
	defer func() {
		for _, p := range pads {
			p.close()
		}
	}()
	defer c.finish()
	ticker := time.NewTicker(8 * time.Millisecond)
	defer ticker.Stop()
	var next time.Time
	for ctx.Err() == nil {
		now := time.Now()
		if !now.Before(next) {
			discover(pads)
			if next.IsZero() && len(pads) == 0 {
				log.Print("No compatible game controller. Waiting for one.")
			}
			next = now.Add(time.Second)
		}
		if c.waiting && c.menu.Poll() != nil {
			c.finish()
		}
		for path, p := range pads {
			s, err := p.read()
			if err != nil {
				c.remove(p)
				delete(pads, path)
				continue
			}
			c.step(p, s, c.now())
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
