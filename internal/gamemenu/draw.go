package gamemenu

import (
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
	scale "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

//go:embed AtkinsonHyperlegible-Regular.ttf
var typeface []byte

const panelAlpha = 244

var (
	background = color.RGBA{18, 20, 23, 255}
	selected   = color.RGBA{29, 33, 39, 255}
	focused    = color.RGBA{38, 46, 56, 255}
	ring       = color.RGBA{173, 216, 244, 255}
	ink        = color.RGBA{245, 247, 250, 255}
	secondary  = color.RGBA{186, 194, 205, 255}
)

type panel struct {
	*image.RGBA
	faces map[int]font.Face
}

func (p panel) round(r image.Rectangle, radius int, c color.RGBA) {
	src := image.NewUniform(c)
	fill := func(b image.Rectangle) { draw.Draw(p.RGBA, b, src, image.Point{}, draw.Src) }
	x, y := r.Min.X, r.Min.Y
	for i := range radius {
		dy := float64(radius-i) - .5
		n := radius - int(math.Round(math.Sqrt(float64(radius*radius)-dy*dy)))
		fill(image.Rect(x+n, y+i, r.Max.X-n, y+i+1))
		fill(image.Rect(x+n, r.Max.Y-i-1, r.Max.X-n, r.Max.Y-i))
	}
	fill(image.Rect(x, y+radius, r.Max.X, r.Max.Y-radius))
}

func (p panel) row(r image.Rectangle, on bool) color.RGBA {
	if on {
		p.round(r, 16, ring)
		p.round(r.Inset(4), 12, focused)
		return ink
	}
	p.round(r, 16, selected)
	return secondary
}

func (p panel) face(size int) font.Face {
	f := p.faces[size]
	if f == nil {
		base, err := opentype.Parse(typeface)
		if err != nil {
			panic(err)
		}
		f, err = opentype.NewFace(base, &opentype.FaceOptions{Size: float64(size), DPI: 72})
		if err != nil {
			panic(err)
		}
		p.faces[size] = f
	}
	return f
}

func (p panel) center(x, y, width, size int, c color.RGBA, s string) {
	x += (width - font.MeasureString(p.face(size), s).Ceil()) / 2
	p.label(x, y, width, size, c, s)
}

func (p panel) label(x, y, width, size int, c color.RGBA, s string) {
	f := p.face(size)
	text := []rune(s)
	for len(text) > 0 && font.MeasureString(f, s).Ceil() > width {
		text = text[:len(text)-1]
		s = string(text) + "…"
	}
	d := font.Drawer{Dst: p.RGBA, Src: image.NewUniform(c), Face: f, Dot: fixed.P(x, y)}
	d.DrawString(s)
}

func entry(e checkpoint.Entry) (string, string) {
	name := e.Name
	if name == "" {
		name = "Auto"
	}
	return name, e.Created.Local().Format("2 Jan 2006   15:04")
}

func (p panel) checkpoint(e checkpoint.Entry, y int, on bool) {
	c := p.row(image.Rect(60, y, 1060, y+80), on)
	name, date := entry(e)
	p.label(96, y+52, 610, 36, c, name)
	p.center(720, y+51, 320, 32, c, date)
}

func (m *menu) draw(dst *image.RGBA) {
	h := []int{690, 840, 840, 610, 550}[m.view]
	if m.view == list {
		h = 390 + 90*max(0, min(6, len(m.entries))-1)
	}
	p := panel{image.NewRGBA(image.Rect(0, 0, 1120, h)), map[int]font.Face{}}
	p.round(p.Bounds(), 32, background)
	title := []string{"Game paused", "Save checkpoint", "Load checkpoint", "Load this checkpoint?", "Quit game?"}[m.view]
	p.label(92, 99, 940, 64, ink, title)
	switch m.view {
	case home:
		for i, s := range choices {
			y := 145 + i*100
			c := p.row(image.Rect(60, y, 1060, y+88), i == m.focus)
			p.label(100, y+58, 910, 44, c, s)
		}
	case keyboard:
		p.round(image.Rect(60, 125, 1050, 202), 16, focused)
		s, c := m.name, ink
		if strings.TrimSpace(s) == "" {
			s, c = m.defaultName, secondary
		}
		tail := s
		for len(tail) > 0 && font.MeasureString(p.face(36), s).Ceil() > 790 {
			tail = tail[1:]
			s = "…" + tail
		}
		p.label(90, 178, 790, 36, c, s)
		p.center(890, 175, 148, 28, secondary, fmt.Sprintf("%d / 40", len(m.name)))
		for i, k := range keys {
			r := keyRect(i)
			c := p.row(r, i == m.focus)
			p.center(r.Min.X, r.Min.Y+51, r.Dx(), 36, c, k)
		}
	case list:
		n := len(m.entries)
		if n == 0 {
			p.label(94, 206, 930, 36, secondary, "No checkpoints yet for this save.")
		}
		if n > 6 {
			p.center(800, 90, 260, 32, secondary, fmt.Sprintf("%d of %d", m.focus+1, n))
		}
		start := max(0, min(m.focus-2, n-6))
		for i := start; i < min(start+6, n); i++ {
			p.checkpoint(m.entries[i], 140+(i-start)*90, i == m.focus)
		}
	case load, quit:
		question, action := "You will lose any unsaved progress.", "Quit game"
		if m.view == load {
			p.checkpoint(m.entries[m.index], 125, false)
			question, action = "Your save in the game will go back too.", "Load checkpoint"
		}
		p.label(94, h-350, 940, 36, secondary, question)
		for i, s := range []string{"Cancel", action} {
			y := h - 316 + i*90
			c := p.row(image.Rect(60, y, 1060, y+80), i == m.focus)
			p.label(100, y+52, 910, 36, c, s)
		}
	}
	p.label(94, h-96, 940, 32, ring, m.notice)
	for _, hint := range []struct {
		x, w        int
		key, action string
	}{
		{72, 176, "Stick or pad", "Move"}, {373, 211, "Bottom button", "Choose"}, {735, 190, "Right button", "Back"},
	} {
		r := image.Rect(hint.x, h-74, hint.x+hint.w, h-26)
		p.round(r, 10, color.RGBA{96, 104, 116, 255})
		p.round(r.Inset(2), 8, selected)
		p.center(hint.x, h-41, hint.w, 28, ink, hint.key)
		p.label(r.Max.X+16, h-41, 115, 28, secondary, hint.action)
	}
	for _, f := range p.faces {
		f.Close()
	}
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.RGBA{0, 0, 0, 112}), image.Point{}, draw.Src)
	w, height := dst.Bounds().Dx(), dst.Bounds().Dy()
	factor := min(float64(height)/1080, float64(w)/1240)
	x, y := int(560*factor), int(float64(h)*factor/2)
	r := image.Rect(w/2-x, height/2-y, w/2+x, height/2+y)
	scale.ApproxBiLinear.Scale(dst, r, p.RGBA, p.Bounds(), draw.Over, &scale.Options{DstMask: image.NewUniform(color.Alpha{panelAlpha})})
}
