package gamepad

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func buttons(codes ...int) sample {
	var s sample
	for _, c := range codes {
		s.keys[c/8] |= 1 << (c % 8)
	}
	return s
}

func at(ms int) time.Time { return time.Unix(1, 0).Add(time.Duration(ms) * time.Millisecond) }

func TestChord(t *testing.T) {
	sel, r, both := buttons(selectKey), buttons(shoulder), buttons(selectKey, shoulder)
	if !both.supported() || sel.supported() || r.supported() {
		t.Fatal("capabilities")
	}
	for _, tc := range []struct {
		name                 string
		first, second, third sample
		start                int
		trigger              bool
	}{
		{"select", sel, sel, sel, 120, false},
		{"shoulder", r, r, r, 120, false},
		{"wrong order", r, both, both, 120, false},
		{"short select", sel, both, both, 99, false},
		{"short shoulder", sel, both, sel, 100, false},
		{"released select", sel, both, r, 100, false},
		{"hold", sel, both, both, 100, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var c chord
			if c.update(at(0), tc.first.keys) || c.update(at(tc.start), tc.second.keys) || c.update(at(tc.start+149), tc.third.keys) || c.update(at(tc.start+150), tc.third.keys) != tc.trigger || c.update(at(1000), tc.third.keys) {
				t.Fatal("chord timing")
			}
		})
	}
}

type fake struct {
	calls   []string
	fail    bool
	actions []Action
}

func (f *fake) Open() error { f.calls = append(f.calls, "pause", "show"); return nil }
func (f *fake) Poll() error { return nil }
func (f *fake) Close()      { f.calls = append(f.calls, "hide", "resume") }
func (f *fake) Press(a Action) (bool, bool) {
	f.actions = append(f.actions, a)
	return a == Choose || a == Back, false
}
func (f *fake) read() (sample, error) { return sample{}, nil }
func (f *fake) close()                { f.calls = append(f.calls, "removed") }
func (f *fake) grab(on bool) error {
	if !on {
		f.calls = append(f.calls, "ungrab")
		return nil
	}
	f.calls = append(f.calls, "grab")
	if f.fail {
		return errors.New("busy")
	}
	return nil
}
func (f *fake) expect(t *testing.T, want ...string) {
	t.Helper()
	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("calls %v want %v", f.calls, want)
	}
}

func TestHandoff(t *testing.T) {
	for _, last := range []int{selectKey, shoulder} {
		f := &fake{}
		p := &pad{device: f}
		c := controller{menu: f, now: func() time.Time { return at(250) }}
		step := func(ms int, k ...int) { c.step(p, buttons(k...), at(ms)) }
		step(0, selectKey)
		step(100, selectKey, shoulder)
		step(250, selectKey, shoulder)
		step(300, last)
		step(320, 0x13b)
		f.expect(t, "pause", "show")
		step(400)
		step(749, south)
		step(750, south)
		step(760)
		c.step(p, sample{y: 1}, at(770))
		step(1119, 0x221)
		step(1120, 0x221)
		step(1220, 0x221)
		step(1250, east)
		step(1280, last)
		f.expect(t, "pause", "show", "grab")
		step(1300)
		f.expect(t, "pause", "show", "grab", "ungrab", "hide", "resume")
		if !reflect.DeepEqual(f.actions, []Action{Down, Down, Down, Back}) {
			t.Fatal(f.actions)
		}
	}
}

func TestLostPadAndGrabFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		f := &fake{fail: fail}
		p := &pad{device: f}
		c := controller{menu: f, now: time.Now, owner: p}
		c.step(p, sample{}, at(0))
		if fail {
			f.expect(t, "grab", "hide", "resume")
		} else {
			c.remove(p)
			f.expect(t, "grab", "removed", "lost")
			next := &pad{device: f}
			c.step(next, buttons(south), at(10))
			f.expect(t, "grab", "removed", "lost")
			c.step(next, sample{}, at(20))
			c.step(next, buttons(east), at(30))
			c.step(next, sample{}, at(40))
			f.expect(t, "grab", "removed", "lost", "grab", "connected", "ungrab", "hide", "resume")
		}
		if c.owner != nil || c.grabbed {
			t.Fatal("pad still held")
		}
	}
}

func (f *fake) Disconnected(lost bool) error {
	if lost {
		f.calls = append(f.calls, "lost")
	} else {
		f.calls = append(f.calls, "connected")
	}
	return nil
}

type changing struct {
	*fake
	next sample
}

func (d *changing) read() (sample, error) { return d.next, nil }

func TestRestAtHandoff(t *testing.T) {
	for _, code := range []int{0, 1, 2, 3, 4, 5, 16, 17} {
		d := &changing{fake: &fake{}}
		p := &pad{device: d}
		c := controller{menu: d, owner: p}
		a := absInfo{min: 0, max: 800, value: 400}
		if code == 2 || code == 5 {
			a.value = 0
		}
		if code >= 16 {
			a.min, a.max, a.value = -1, 1, 0
		}
		var rest sample
		rest.axis(code, a)
		a.value = a.max
		d.next.axis(code, a)
		c.step(p, rest, at(0))
		d.expect(t)
		c.step(p, d.next, at(8))
		d.expect(t)
		d.next = rest
		c.step(p, rest, at(16))
		d.expect(t, "grab")
		c.closing = true
		d.next.axis(code, a)
		c.step(p, rest, at(20))
		d.expect(t, "grab")
		c.step(p, d.next, at(24))
		d.expect(t, "grab")
		d.next = rest
		c.step(p, rest, at(32))
		d.expect(t, "grab", "ungrab", "hide", "resume")
	}
}

func TestDrift(t *testing.T) {
	var p pad
	for _, v := range []int32{300, 500, 550} {
		var s sample
		s.axis(3, absInfo{max: 800, value: v, flat: 150})
		if !p.rest(s, at(0)) {
			t.Fatal(v)
		}
	}
	var s sample
	s.axis(3, absInfo{max: 800, value: 551})
	if p.rest(s, at(10)) || p.rest(buttons(south), at(2010)) || p.rest(s, at(2020)) {
		t.Fatal("button reset")
	}
	s.axis(3, absInfo{max: 800, value: 552})
	if p.rest(s, at(4019)) || !p.rest(s, at(4020)) {
		t.Fatal("drift")
	}
}

func TestQueuedTaps(t *testing.T) {
	for _, vendor := range []int{0, 0x057e} {
		f := &fake{}
		p := &pad{device: f, vendor: vendor}
		var q queue
		c := controller{menu: f, now: time.Now, owner: p, grabbed: true}
		var s sample
		for range 2 {
			q.event(&s, 1, 0x221, 1)
			q.event(&s, 1, 0x221, 0)
		}
		c.step(p, s, at(0))
		s = sample{}
		q.event(&s, 1, south, 1)
		q.event(&s, 0, 3, 0)
		q.event(&s, 1, east, 1)
		q.event(&s, 0, 0, 0)
		c.step(p, s, at(10))
		c.step(p, buttons(south), at(20))
		want := Choose
		if vendor != 0 {
			want = Back
		}
		if !reflect.DeepEqual(f.actions, []Action{Down, Down, want}) {
			t.Fatal(f.actions)
		}
	}
}

func TestTriggerAndHatStayHeld(t *testing.T) {
	for _, code := range []int{2, 5, 16, 17} {
		var p pad
		var s sample
		s.axis(code, absInfo{max: 800, value: 800})
		if p.rest(s, at(0)) || p.rest(s, at(2000)) {
			t.Fatal(code)
		}
	}
}

func TestSwitchChoose(t *testing.T) {
	if buttons(east).action(0x057e) != Choose || buttons(south).action(0x057e) != Back {
		t.Fatal("Switch layout")
	}
}

func axisSample(code int, value int32) sample {
	var s sample
	s.axis(code, absInfo{max: 800, value: value})
	return s
}

func TestHalfDeflection(t *testing.T) {
	for _, code := range []int{0, 1, 2, 3, 4, 5} {
		var p pad
		limit := int32(600)
		if code == 2 || code == 5 {
			limit = 400
		}
		s := axisSample(code, limit)
		if p.rest(s, at(0)) || p.rest(s, at(5000)) {
			t.Errorf("held %d", code)
		}
		s = axisSample(code, limit-1)
		if p.rest(s, at(5010)) || !p.rest(s, at(7010)) {
			t.Errorf("worn %d", code)
		}
	}
}

func TestSlowDrift(t *testing.T) {
	var p pad
	for i := 0; i <= 40; i++ {
		// Sweep between 510 and 594 without staying in one band.
		v := int32(510 + 6*min(i%28, 28-i%28))
		if p.rest(axisSample(1, v), at(i*100)) {
			if i < 40 {
				t.Fatal("moved outside starting band", i)
			}
			return
		}
	}
	t.Fatal("never settled")
}

func TestWornFocus(t *testing.T) {
	d := &changing{fake: &fake{}, next: axisSample(1, 570)}
	p := &pad{device: d}
	c := controller{owner: p, menu: d, now: time.Now}
	c.step(p, axisSample(1, 560), at(0))
	c.step(p, d.next, at(2000))
	d.expect(t, "grab")
	c.step(p, axisSample(1, 610), at(2010))
	if len(d.actions) != 0 {
		t.Fatal(d.actions)
	}
	c.step(p, axisSample(1, 611), at(2020))
	if !reflect.DeepEqual(d.actions, []Action{Down}) {
		t.Fatal(d.actions)
	}
}

type operation struct {
	*fake
	session, closeMenu bool
	ms                 int
}

func (o *operation) Press(a Action) (bool, bool) {
	o.actions = append(o.actions, a)
	if !o.session {
		o.ms += 101
	}
	return o.closeMenu, o.session
}

func TestBusyPress(t *testing.T) {
	for _, session := range []bool{false, true} {
		o := &operation{fake: &fake{}, session: session}
		p := &pad{device: o}
		c := controller{owner: p, grabbed: true, menu: o, now: func() time.Time { return at(o.ms) }}
		s := buttons(south)
		s.events = []keyEvent{{south, true}, {south, false}, {south, true}}
		c.step(p, s, at(0))
		c.step(p, s, at(o.ms+499))
		c.step(p, buttons(south), at(o.ms+600))
		if len(o.actions) != 1 {
			t.Errorf("replayed %v", o.actions)
		}
		c.step(p, sample{}, at(o.ms+610))
		c.step(p, buttons(south), at(o.ms+620))
		if len(o.actions) != 2 {
			t.Errorf("new tap %v", o.actions)
		}
	}
}

func TestBusyBaseline(t *testing.T) {
	o := &operation{fake: &fake{}, session: true}
	d := &changing{fake: o.fake, next: buttons(0x221)}
	p := &pad{device: d}
	c := controller{owner: p, grabbed: true, menu: o, now: func() time.Time { return at(0) }}
	c.step(p, buttons(south), at(0))
	c.step(p, d.next, at(600))
	c.step(p, d.next, at(1100))
	if !reflect.DeepEqual(o.actions, []Action{Choose}) {
		t.Fatal(o.actions)
	}
}

func TestLostDuringClose(t *testing.T) {
	for _, load := range []bool{false, true} {
		o := &operation{fake: &fake{}, session: load, closeMenu: true}
		p := &pad{device: o}
		c := controller{owner: p, grabbed: true, menu: o, now: time.Now}
		c.step(p, buttons(south), at(0))
		c.remove(p)
		if load {
			o.expect(t, "removed", "lost")
			c.step(&pad{device: o}, sample{}, at(600))
			o.expect(t, "removed", "lost", "grab", "connected")
			if c.closing {
				t.Fatal("still closing")
			}
		} else {
			o.expect(t, "removed", "hide", "resume")
		}
	}
}
