package overlay

import (
	"context"
	"errors"
	"image"
	"os"
	"runtime"
	"time"
)

// Each opening owns a connection. Closing it also drops all server objects.
type Window struct {
	*client
	surface, layer uint32
	size           image.Point
	events         chan event
	done           chan struct{}
}

func Probe(ctx context.Context) error {
	c, err := connect(ctx)
	if err != nil {
		return err
	}
	return c.sock.Close()
}

func Show(ctx context.Context, paint func(*image.RGBA)) (*Window, error) {
	c, err := connect(ctx)
	if err != nil {
		return nil, err
	}
	w := &Window{client: c, events: make(chan event, 16), done: make(chan struct{})}
	w.create()
	c.sock.SetReadDeadline(time.Now().Add(2 * time.Second))
	for c.err == nil && w.size.X == 0 {
		e, err := c.next()
		if err == nil {
			err = w.handle(e, paint)
		}
		if err != nil {
			c.sock.Close()
			return nil, err
		}
	}
	if c.err != nil {
		c.sock.Close()
		return nil, c.err
	}
	c.sock.SetReadDeadline(time.Time{})
	go w.read()
	return w, nil
}

func (w *Window) create() {
	w.surface, w.layer = w.id(), w.id()
	w.send(w.compositor, 0, w.surface)
	w.send(w.shell, 0, w.layer, w.surface, 0, 3, "iglo-menu") // OVERLAY
	w.send(w.layer, 1, 15)                                    // all edges
	w.send(w.layer, 0, 0, 0)
	w.send(w.layer, 2, -1)
	w.send(w.layer, 4, 0) // no keyboard
	region := w.id()
	w.send(w.compositor, 1, region)
	w.send(w.surface, 5, region) // empty input
	w.send(region, 0)
	w.send(w.surface, 6)
}

func (w *Window) read() {
	defer close(w.events)
	for {
		e, err := w.next()
		if err != nil {
			return
		}
		select {
		case w.events <- e:
		case <-w.done:
			return
		}
	}
}

func (w *Window) Poll(paint func(*image.RGBA)) error {
	for {
		select {
		case e, ok := <-w.events:
			if !ok {
				return errors.New("compositor disconnected")
			}
			if err := w.handle(e, paint); err != nil {
				return err
			}
		default:
			return nil
		}
	}
}

func (w *Window) handle(e event, paint func(*image.RGBA)) error {
	if e.object != w.layer {
		return nil
	}
	if e.op != 0 || len(e.args) != 12 {
		return errors.New("menu layer closed")
	}
	size := image.Pt(int(e.word(1)), int(e.word(2)))
	if size.X <= 0 || size.Y <= 0 || size.X > 8192 || size.Y > 8192 || size.X*size.Y > 16<<20 {
		return errors.New("unsupported output size")
	}
	w.send(w.layer, 6, e.word(0))
	if w.size == size {
		return w.err
	}
	w.size = size
	return w.Draw(paint)
}

// Use a fresh file for each change. After commit the compositor keeps
// its own reference. No writer can overwrite a frame still in use.
func (w *Window) Draw(paint func(*image.RGBA)) error {
	img := image.NewRGBA(image.Rectangle{Max: w.size})
	paint(img)
	argb(img.Pix)
	dir := ""
	if runtime.GOOS == "linux" {
		dir = "/dev/shm"
	}
	f, err := os.CreateTemp(dir, "iglo-menu-*")
	if err != nil {
		return err
	}
	defer f.Close()
	if err = os.Remove(f.Name()); err != nil {
		return err
	}
	if _, err = f.Write(img.Pix); err != nil {
		return err
	}
	pool, buf := w.id(), w.id()
	w.send(w.shm, 0, pool, f, len(img.Pix))
	w.send(pool, 0, buf, 0, w.size.X, w.size.Y, img.Stride, 0)
	w.send(pool, 1)
	w.send(w.surface, 1, buf, 0, 0)
	w.send(w.surface, 2, 0, 0, w.size.X, w.size.Y)
	w.send(w.surface, 6)
	w.send(buf, 0)
	return w.err
}

// Wayland v1 ARGB8888, 2026-12-30. Sway must keep sending game frames.
func argb(p []byte) {
	for len(p) >= 4 {
		a := min(p[3], 254)
		native.PutUint32(p, uint32(a)<<24|uint32(min(p[0], a))<<16|uint32(min(p[1], a))<<8|uint32(min(p[2], a)))
		p = p[4:]
	}
}

func (w *Window) Close() {
	defer w.sock.Close()
	defer close(w.done)
	w.send(w.layer, 7)
	w.send(w.surface, 0)
	sync := w.id()
	w.send(display, 0, sync)
	timeout := time.NewTimer(300 * time.Millisecond)
	defer timeout.Stop()
	for w.err == nil {
		select {
		case e, ok := <-w.events:
			if !ok || e.object == sync {
				return
			}
		case <-timeout.C:
			return
		}
	}
}
