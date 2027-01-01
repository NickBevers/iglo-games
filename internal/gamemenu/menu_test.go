package gamemenu

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
	"github.com/NickBevers/iglo-games/internal/gamepad"
)

type fake struct {
	noCheckpoints bool
	entries       []checkpoint.Entry
	name, id      string
	paused        bool
	err           error
}

func (f *fake) HasCheckpoints() bool                              { return !f.noCheckpoints }
func (f *fake) Resume(context.Context) error                      { f.paused = false; return nil }
func (f *fake) SetPaused(_ context.Context, b bool) (bool, error) { f.paused = b; return b, nil }
func (f *fake) Save(_ context.Context, s string) (checkpoint.Entry, error) {
	f.name = s
	return checkpoint.Entry{}, f.err
}
func (f *fake) Load(_ context.Context, id string) error          { f.id = id; return f.err }
func (f *fake) List(context.Context) ([]checkpoint.Entry, error) { return f.entries, f.err }

var stamp = time.Date(2026, 12, 30, 18, 24, 0, 0, time.Local)

func history(n int) []checkpoint.Entry {
	entries := make([]checkpoint.Entry, n)
	for i := range entries {
		entries[i] = checkpoint.Entry{ID: fmt.Sprint(i), Created: stamp.Add(-time.Duration(i) * time.Minute).UTC()}
	}
	if n > 0 {
		entries[0].Name = "Before the race"
	}
	if n > 2 {
		entries[2].Name = strings.Repeat("W", 40)
	}
	return entries
}

func (m *menu) press(a ...gamepad.Action) bool {
	for _, k := range a {
		if m.act(k, stamp) {
			return true
		}
	}
	return false
}

func TestSave(t *testing.T) {
	f := &fake{}
	m := menu{ctx: t.Context(), session: f}
	if !m.press(gamepad.Choose) {
		t.Fatal("resume")
	}
	m.press(gamepad.Down, gamepad.Choose, gamepad.Choose)
	if !m.calledSession || f.name != "18:24" || m.view != home || m.focus != 0 {
		t.Fatal(f.name)
	}
	m.press(gamepad.Down, gamepad.Choose, gamepad.Up, gamepad.Left)
	if m.focus != 33 {
		t.Fatal(m.focus)
	}
	m.focus = 0
	for range 41 {
		m.press(gamepad.Choose)
	}
	if m.calledSession || m.name != strings.Repeat("A", 40) || m.notice == "" {
		t.Fatal(m.name)
	}
	m.focus = submit
	m.press(gamepad.Left, gamepad.Choose, gamepad.Right)
	f.err = errors.New("private_code")
	m.press(gamepad.Choose)
	if m.view != keyboard || len(f.name) != 39 || m.notice != "Could not save a checkpoint." {
		t.Fatal(m.notice)
	}
	f.err = nil
	m.press(gamepad.Choose)
	if m.view != home || f.name != strings.Repeat("A", 39) {
		t.Fatal(f.name)
	}
}

func TestList(t *testing.T) {
	for _, n := range []int{0, 1, 80} {
		f := &fake{entries: history(n), paused: true}
		m := menu{ctx: t.Context(), session: f}
		m.press(gamepad.Down, gamepad.Down, gamepad.Choose)
		if !m.calledSession {
			t.Fatal("list accepted queued input")
		}
		for range 90 {
			m.press(gamepad.Down)
		}
		m.press(gamepad.Choose)
		if n == 0 {
			if m.view != list || m.focus != 0 {
				t.Fatal(m.view)
			}
			continue
		}
		if m.view != load || m.focus != 0 || m.index != n-1 {
			t.Fatal(m.index)
		}
		m.press(gamepad.Choose)
		if m.view != list || m.focus != n-1 || f.id != "" {
			t.Fatal("unsafe default")
		}
		f.err = checkpoint.ErrMissing
		if m.press(gamepad.Choose, gamepad.Down, gamepad.Choose) || m.notice == "" || m.focus != 0 {
			t.Fatal("failed load")
		}
		f.err = nil
		if !m.press(gamepad.Down, gamepad.Choose) || f.id != fmt.Sprint(n-1) || !f.paused || !m.calledSession || m.view != home {
			t.Fatal("load")
		}
		m.resume()
		if f.paused {
			t.Fatal("load kept TV pause")
		}
	}
}
func TestMenuWithoutCheckpoints(t *testing.T) {
	m := menu{session: &fake{noCheckpoints: true}}
	if got := m.choices(); !slices.Equal(got, []string{"Resume", "Quit game"}) {
		t.Fatal(got)
	}
	m.press(gamepad.Up)
	if m.focus != 0 || !m.press(gamepad.Choose) || !m.play {
		t.Fatal("resume")
	}
	m.play = false
	m.press(gamepad.Down, gamepad.Down)
	if m.focus != 1 {
		t.Fatal(m.focus)
	}
	for _, cancel := range []gamepad.Action{gamepad.Back, gamepad.Choose} {
		if m.press(gamepad.Choose) || m.view != quit || m.focus != 0 {
			t.Fatal("quit confirmation")
		}
		if m.press(cancel) || m.view != home || m.focus != 1 || m.quitting {
			t.Fatal("cancel quit")
		}
	}
	if !m.press(gamepad.Choose, gamepad.Down, gamepad.Choose) || !m.quitting {
		t.Fatal("quit")
	}
}

func TestQuit(t *testing.T) {
	m := menu{session: &fake{}, focus: 3}
	if m.press(gamepad.Choose, gamepad.Choose) || m.view != home || m.quitting {
		t.Fatal("unsafe quit")
	}
	if !m.press(gamepad.Choose, gamepad.Down, gamepad.Choose) || !m.quitting {
		t.Fatal("quit")
	}
}

func screens() map[string]menu {
	entries := history(12)
	return map[string]menu{
		"home":  {session: &fake{}},
		"3ds":   {session: &fake{noCheckpoints: true}},
		"save":  {view: keyboard, focus: submit, defaultName: "18:24"},
		"long":  {view: keyboard, name: strings.Repeat("W", 40), notice: "Use up to 40 characters."},
		"list":  {view: list, entries: entries, focus: 2},
		"empty": {view: list},
		"load":  {view: load, entries: entries},
		"quit":  {view: quit},
		"error": {view: load, entries: entries, index: 2, notice: "This checkpoint needs a different emulator version."},
	}
}

func TestTranslucent(t *testing.T) {
	for name, m := range screens() {
		img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
		m.draw(img)
		for i := 3; i < len(img.Pix); i += 4 {
			if img.Pix[i] == 255 {
				t.Fatalf("%s opaque pixel %d", name, i/4)
			}
		}
	}
}

func TestHomeHeight(t *testing.T) {
	for _, test := range []struct {
		noCheckpoints bool
		height        int
	}{{false, 690}, {true, 490}} {
		m := menu{session: &fake{noCheckpoints: test.noCheckpoints}}
		m.draw(image.NewRGBA(image.Rect(0, 0, 1920, 1080)))
		if got := m.cache.RGBA.Bounds().Dy(); got != test.height {
			t.Fatal(got, test.height)
		}
	}
}

func TestFrames(t *testing.T) {
	dir := os.Getenv("IGLO_MENU_FRAMES")
	if dir == "" {
		t.Skip("Set IGLO_MENU_FRAMES to the output directory.")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for name, m := range screens() {
		for _, w := range []int{1920, 1280} {
			img := image.NewRGBA(image.Rect(0, 0, w, w*9/16))
			m.draw(img)
			f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%d.png", name, w)))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, img)
			if e := f.Close(); err != nil || e != nil {
				t.Fatal(err, e)
			}
		}
	}
}

func TestContrast(t *testing.T) {
	// Use black behind the letters and white behind the panel.
	luminance := func(c color.RGBA, behind float64) float64 {
		channel := func(v uint8) float64 {
			x := (float64(v)*panelAlpha/255 + behind*(255-panelAlpha)) / 255
			if x <= .04045 {
				return x / 12.92
			}
			return math.Pow((x+.055)/1.055, 2.4)
		}
		return .2126*channel(c.R) + .7152*channel(c.G) + .0722*channel(c.B)
	}
	for _, fg := range []color.RGBA{ink, secondary, ring} {
		for _, bg := range []color.RGBA{background, selected, focused} {
			if ratio := (luminance(fg, 0) + .05) / (luminance(bg, 1) + .05); ratio < 4.5 {
				t.Fatal(fg, bg, ratio)
			}
		}
	}
}

func TestUnavailableDisplay(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "")
	f := &fake{}
	m := menu{ctx: t.Context(), session: f}
	if m.Open() == nil || f.paused {
		t.Fatal("failed display left session paused")
	}
}

func BenchmarkSelection1080(b *testing.B) {
	m := menu{session: &fake{}}
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	m.draw(img)
	for b.Loop() {
		m.focus = 1 - m.focus
		m.draw(img)
	}
}

func TestCachedFrame(t *testing.T) {
	for name, m := range screens() {
		img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
		m.draw(img)
		m.focus = 1
		if name == "save" {
			m.name = "A"
		}
		if name == "home" {
			m.notice = "Controller disconnected. Connect one to continue."
		}
		if name == "list" {
			m.focus = 5
		}
		m.draw(img)
		fresh := screens()[name]
		fresh.focus, fresh.name, fresh.notice = m.focus, m.name, m.notice
		want := image.NewRGBA(img.Bounds())
		fresh.draw(want)
		if !bytes.Equal(img.Pix, want.Pix) {
			t.Fatal(name)
		}
	}
}
