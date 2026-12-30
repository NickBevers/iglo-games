package gamepad

import (
	"path/filepath"
	"syscall"
	"unsafe"
)

// Linux evdev v1.0.1, 2026-12-30. Sample the kernel state so a queue
// overflow or a slow checkpoint cannot leave a button down.
type evdev struct {
	fd   int
	axes []axis
}
type axis struct {
	code      int
	low, high int32
}
type absInfo struct{ value, min, max, fuzz, flat, resolution int32 }

func (d *evdev) get(code int, size uintptr, data unsafe.Pointer) error {
	_, _, err := syscall.Syscall(syscall.SYS_IOCTL, uintptr(d.fd), 0x80004500|size<<16|uintptr(code), uintptr(data))
	if err != 0 {
		return err
	}
	return nil
}
func (d *evdev) grab(on bool) error {
	var value uintptr
	if on {
		value = 1
	}
	_, _, err := syscall.Syscall(syscall.SYS_IOCTL, uintptr(d.fd), 0x40044590, value)
	if err != 0 {
		return err
	}
	return nil
}
func (d *evdev) close() {
	if d.fd >= 0 {
		syscall.Close(d.fd)
		d.fd = -1
	}
}

func discover(pads map[string]*pad) {
	paths, _ := filepath.Glob("/dev/input/event*")
	for _, path := range paths {
		if pads[path] != nil {
			continue
		}
		fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
		if err != nil {
			continue
		}
		d := &evdev{fd: fd}
		var caps keys
		if d.get(0x21, unsafe.Sizeof(caps), unsafe.Pointer(&caps)) != nil || !caps.supported() {
			d.close()
			continue
		}
		for _, code := range []int{0, 1, 16, 17} {
			var a absInfo
			if d.get(0x40+code, unsafe.Sizeof(a), unsafe.Pointer(&a)) == nil && a.max > a.min {
				delta := (a.max - a.min) / 4
				d.axes = append(d.axes, axis{code, a.min + delta, a.max - delta})
			}
		}
		pads[path] = &pad{device: d}
	}
}

func (d *evdev) read() (sample, error) {
	var s sample
	if err := d.get(0x18, unsafe.Sizeof(s.keys), unsafe.Pointer(&s.keys)); err != nil {
		return s, err
	}
	for _, ax := range d.axes {
		var a absInfo
		if err := d.get(0x40+ax.code, unsafe.Sizeof(a), unsafe.Pointer(&a)); err != nil {
			return s, err
		}
		v := 0
		if a.value <= ax.low {
			v = -1
		} else if a.value >= ax.high {
			v = 1
		} else {
			continue
		}
		if ax.code%2 == 0 {
			s.x = v
		} else {
			s.y = v
		}
	}
	return s, nil
}
