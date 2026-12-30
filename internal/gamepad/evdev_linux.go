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
	axes []int
	queue
}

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
		var id [4]uint16
		if d.get(2, unsafe.Sizeof(id), unsafe.Pointer(&id)) != nil {
			d.close()
			continue
		}
		for _, code := range []int{0, 1, 2, 3, 4, 5, 16, 17, 18, 19, 20, 21, 22, 23} {
			var a absInfo
			if d.get(0x40+code, unsafe.Sizeof(a), unsafe.Pointer(&a)) == nil && a.max > a.min {
				d.axes = append(d.axes, code)
			}
		}
		pads[path] = &pad{device: d, vendor: int(id[1])}
	}
}

func (d *evdev) read() (sample, error) {
	var s sample
	type event struct {
		stamp      syscall.Timeval
		kind, code uint16
		value      int32
	}
	var events [64]event
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&events)), int(unsafe.Sizeof(events)))
	for {
		n, err := syscall.Read(d.fd, buf)
		if err == syscall.EAGAIN {
			break
		}
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return s, err
		}
		if n == 0 {
			return s, syscall.ENODEV
		}
		for _, e := range events[:n/int(unsafe.Sizeof(event{}))] {
			d.event(&s, int(e.kind), int(e.code), int(e.value))
		}
	}
	if err := d.get(0x18, unsafe.Sizeof(s.keys), unsafe.Pointer(&s.keys)); err != nil {
		return s, err
	}
	for _, ax := range d.axes {
		var a absInfo
		if err := d.get(0x40+ax, unsafe.Sizeof(a), unsafe.Pointer(&a)); err != nil {
			return s, err
		}
		s.axis(ax, a)
	}
	return s, nil
}
