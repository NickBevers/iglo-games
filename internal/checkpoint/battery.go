package checkpoint

import (
	"bytes"
	"io"
	"os"
	"syscall"
	"time"

	"github.com/NickBevers/iglo-games/internal/fileflags"
)

func batteryTime(dir *os.Root, name string, uid uint32, n64, nes bool) (time.Time, error) {
	var zero time.Time
	// Atomic replacement can change the inode between Lstat and Open.
	for range 4 {
		f, info, err := checkedOpen(dir, name, false, fileflags.NoAtime)
		if err == ErrInvalid {
			continue
		}
		if err != nil {
			return zero, err
		}
		defer f.Close()
		if info.ModTime().After(time.Now().Add(24*time.Hour)) || !owned(info, uid, false) || info.Sys().(*syscall.Stat_t).Nlink > 1 {
			return zero, ErrInvalid
		}
		changed, err := progress(f, info.Size(), n64, nes)
		if err != nil || !changed {
			return zero, err
		}
		return info.ModTime().UTC(), nil
	}
	return zero, ErrInvalid
}

func progress(r io.Reader, size int64, n64, nes bool) (bool, error) {
	// NES boards can have small or irregular battery sizes.
	if !n64 && !nes && (size < 512 || size&(size-1) != 0) {
		return false, ErrInvalid
	}
	const pak = 32 << 10
	const total = 2048 + 4*pak + 32768 + 131072
	if size <= 0 || size > 8<<20 || n64 && size != total {
		return false, ErrInvalid
	}
	b, err := io.ReadAll(io.LimitReader(r, size+1))
	if err != nil || int64(len(b)) != size {
		return false, ErrInvalid
	}
	if bytes.Count(b, b[:1]) == len(b) {
		return false, nil
	}
	if !n64 {
		return true, nil
	}

	// Mupen64Plus Next 8623e490a877, libretro_memory.h:12 and
	// libretro.c:1781, mempak.c:98 (2026-12-31). Page zero holds random
	// IDs. Both index pages start with checksum 123*3 mod 256.
	if !erased(b[:2048]) || !erased(b[2048+4*pak:]) {
		return true, nil
	}
	for i := range 4 {
		p := b[2048+i*pak : 2048+(i+1)*pak]
		if !bytes.Equal(p[256:512], emptyIndex[:]) || !bytes.Equal(p[512:768], emptyIndex[:]) || bytes.Count(p[768:], []byte{0}) != pak-768 {
			return true, nil
		}
	}
	return false, nil
}

func erased(b []byte) bool { return bytes.Count(b, []byte{0xff}) == len(b) }

var emptyIndex = func() (page [256]byte) {
	page[1] = 0x71
	for i := 11; i < len(page); i += 2 {
		page[i] = 3
	}
	return
}()
