package overlay

import (
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// Linux memfd_create v3.17, 2026-12-30. Go omits the number on amd64.
func buffer() (*os.File, error) {
	var call uintptr
	switch runtime.GOARCH {
	case "amd64":
		call = 319
	case "arm64", "riscv64", "loong64":
		call = 279
	case "386":
		call = 356
	case "arm":
		call = 385
	case "ppc64", "ppc64le":
		call = 360
	case "s390x":
		call = 350
	case "mips", "mipsle":
		call = 4354
	case "mips64", "mips64le":
		call = 5314
	default:
		return nil, syscall.ENOSYS
	}
	name := []byte("iglo-menu\x00")
	fd, _, err := syscall.Syscall(call, uintptr(unsafe.Pointer(&name[0])), 1, 0)
	if err != 0 {
		return nil, err
	}
	return os.NewFile(fd, "iglo-menu"), nil
}
