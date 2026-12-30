package overlay

import (
	"image"
	"net"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestRequests(t *testing.T) {
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	socket := func(fd int) *net.UnixConn {
		f := os.NewFile(uintptr(fd), "wl")
		defer f.Close()
		conn, err := net.FileConn(f)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		return conn.(*net.UnixConn)
	}
	s, peer := socket(pair[0]), socket(pair[1])
	peer.SetDeadline(time.Now().Add(2 * time.Second))
	server := client{sock: peer}
	w := Window{client: &client{sock: s, last: 4, compositor: 2, shm: 3, shell: 4}}
	w.create()
	paint := func(img *image.RGBA) {}
	for _, size := range []int{120, 160} {
		args := native.AppendUint32(nil, 42)
		args = native.AppendUint32(args, uint32(size))
		args = native.AppendUint32(args, 90)
		if err := w.handle(event{w.layer, 0, args}, paint); err != nil {
			t.Fatal(err)
		}
	}
	if w.handle(event{object: w.layer, op: 1}, paint) == nil {
		t.Fatal("closed layer")
	}
	end := w.id()
	w.send(display, 1, end)
	var pool, region uint32
	var input, keyboard, layer bool
	var widths []uint32
	commits := 0
	for {
		e, err := server.next()
		if err != nil {
			t.Fatal(err)
		}
		if e.object == display {
			break
		}
		switch e.object {
		case w.compositor:
			if e.op == 1 {
				region = e.word(0)
			}
		case region:
			if e.op != 0 {
				t.Fatal("input region is not empty")
			}
		case w.shell:
			layer = e.word(3) == 3
		case w.layer:
			if e.op == 4 {
				keyboard = e.word(0) == 0
			}
		case w.shm:
			pool = e.word(0)
		case pool:
			if e.op == 0 {
				if e.word(5) != 0 {
					t.Fatal("expected ARGB8888")
				}
				widths = append(widths, e.word(2))
			}
		case w.surface:
			switch e.op {
			case 4:
				t.Fatal("opaque region request")
			case 5:
				input = region != 0 && e.word(0) == region
			case 6:
				commits++
			}
		}
	}
	if !input || !keyboard || !layer || commits != 3 || len(widths) != 2 || widths[0] != 120 || widths[1] != 160 {
		t.Fatal(input, keyboard, layer, commits, widths)
	}
	peer.Close()
	if _, err := w.next(); err == nil {
		t.Fatal("lost compositor")
	}
}

func TestAllPixels(t *testing.T) {
	pix := make([]byte, 1920*1080*4)
	for i := 0; i < len(pix); i += 4 {
		copy(pix[i:], []byte{255, 80, 40, 255})
	}
	argb(pix)
	for i := 0; i < len(pix); i += 4 {
		if native.Uint32(pix[i:]) != 0xfefe5028 {
			t.Fatal(i / 4)
		}
	}
}
