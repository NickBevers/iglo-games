package gamepad

import "time"

// Linux evdev v1.0.1, 2026-12-30.
type absInfo struct{ value, min, max, fuzz, flat, resolution int32 }

func (s *sample) axis(code int, a absInfo) {
	// Double the units to keep the exact midpoint of odd ranges.
	span := 2 * (int64(a.max) - int64(a.min))
	offset := 2 * (int64(a.value) - int64(a.min))
	trigger := code == 2 || code == 5
	if !trigger {
		offset -= span / 2
	}
	distance := max(offset, -offset)
	held := distance*4 >= span
	if trigger {
		held = distance*2 >= span
	}
	if !held && distance <= max(span/8, 2*int64(a.flat)) {
		return
	}
	if code >= 16 {
		s.held = true
		s.hat[code%2] = true
	} else {
		s.held = s.held || held
		s.offsets[code], s.band[code] = offset, span/16
	}
	if !held || (code != 0 && code != 1 && code != 16 && code != 17) {
		return
	}
	v := 1
	if offset < 0 {
		v = -1
	}
	if code%2 == 0 {
		s.x = v
	} else {
		s.y = v
	}
}

func (s sample) steady(i int, start int64) bool {
	d := s.offsets[i] - start
	return max(d, -d) <= s.band[i]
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
	if p.since.IsZero() {
		p.since, p.steadySince, p.offsets = now, now, s.offsets
	}
	for i, start := range p.offsets {
		if !s.steady(i, start) {
			p.steadySince, p.offsets = now, s.offsets
			break
		}
	}
	// Bound the wait for slow drift below half deflection.
	return now.Sub(p.steadySince) >= 2*time.Second || now.Sub(p.since) >= 4*time.Second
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
