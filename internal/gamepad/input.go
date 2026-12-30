package gamepad

import "time"

// Linux evdev v1.0.1, 2026-12-30.
type absInfo struct{ value, min, max, fuzz, flat, resolution int32 }

func (s *sample) axis(code int, a absInfo) {
	span := int64(a.max) - int64(a.min)
	offset := int64(a.value) - int64(a.min)
	if code != 2 && code != 5 {
		offset -= span / 2
	}
	if max(offset, -offset) <= max(span/8, int64(a.flat)) {
		return
	}
	if code == 2 || code == 5 || code >= 16 {
		s.held = true
	} else {
		s.offsets[code] = offset
	}
	if code != 0 && code != 1 && code != 16 && code != 17 {
		return
	}
	v := 0
	if offset*4 <= -span {
		v = -1
	} else if offset*4 >= span {
		v = 1
	} else {
		return
	}
	if code%2 == 0 {
		s.x = v
	} else {
		s.y = v
	}
}

func (p *pad) rest(s sample, now time.Time) bool {
	if s.keys != (keys{}) || s.held {
		p.since = time.Time{}
		return false
	}
	if len(s.events) > 0 {
		p.since = time.Time{}
	}
	if s.offsets == ([6]int64{}) {
		p.offsets = s.offsets
		p.since = time.Time{}
		return s.x == 0 && s.y == 0
	}
	if p.since.IsZero() || p.offsets != s.offsets {
		p.since, p.offsets = now, s.offsets
	}
	return now.Sub(p.since) >= 2*time.Second
}

type keyEvent struct {
	code int
	down bool
}
type queue struct{ dropped bool }

func (q *queue) event(s *sample, kind, code, value int) {
	switch {
	case kind == 0 && code == 3:
		q.dropped = true
		s.events = nil
	case kind == 0 && code == 0:
		q.dropped = false
	case kind == 1 && !q.dropped && code < len(s.keys)*8 && (value == 0 || value == 1):
		s.events = append(s.events, keyEvent{code, value == 1})
	}
}
