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
func (f *fake) Press(a Action) bool {
	f.actions = append(f.actions, a)
	return a == Choose || a == Back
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
		c := controller{menu: f, owner: p}
		c.step(p, sample{}, at(0))
		if fail {
			f.expect(t, "grab", "hide", "resume")
		} else {
			c.remove(p)
			f.expect(t, "grab", "removed", "hide", "resume")
		}
		if c.owner != nil || c.grabbed {
			t.Fatal("pad still held")
		}
	}
}
