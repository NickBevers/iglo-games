package checkpoint

import (
	"bytes"
	"io"
	"os"
	"syscall"
	"time"

	"github.com/NickBevers/iglo-games/internal/fileflags"
)

func batteryTime(dir *os.Root, name string, uid uint32, n64, nes bool, disk *DiskImage) (time.Time, error) {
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
		var changed bool
		if disk != nil {
			changed, err = disk.Changed(f, info.Size())
		} else {
			changed, err = progress(f, info.Size(), n64, nes)
		}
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

// DiskImage identifies the original file in the stable read only library.
type DiskImage struct{ Library, ROM string }

// FCEUmm dac51b8e48af src/fds.c SubLoad and drivers/libretro/libretro.c
// retro_get_memory_data, checked 2027-01-01. SAVE_RAM is the unmodified
// side data without the optional header. Short sides have zero padding.
// ReadAt leaves the battery offset intact for the checkpoint backup.
func (d DiskImage) Changed(save io.ReaderAt, size int64) (bool, error) {
	const side = 65500
	if size < side || size > 8*side || size%side != 0 {
		return false, ErrInvalid
	}
	root, err := os.OpenRoot(d.Library)
	if err != nil {
		return false, ErrInvalid
	}
	defer root.Close()
	info, err := root.Lstat(d.ROM)
	if err != nil || !info.Mode().IsRegular() {
		return false, ErrInvalid
	}
	rom, err := root.Open(d.ROM)
	if err != nil {
		return false, ErrInvalid
	}
	defer rom.Close()
	var header [16]byte
	if _, err := io.ReadFull(rom, header[:]); err != nil {
		return false, ErrInvalid
	}
	var offset, sides int64
	switch {
	case string(header[:4]) == "FDS\x1a":
		offset, sides = 16, int64(header[4])
	case string(header[1:15]) == "*NINTENDO-HVC*":
		sides = info.Size() / side
	default:
		return false, ErrInvalid
	}
	if size != min(8, max(1, sides))*side {
		return false, ErrInvalid
	}
	var original, current [16384]byte
	for pos := int64(0); pos < size; {
		n := min(int64(len(original)), size-pos)
		available := max(0, min(n, info.Size()-offset-pos))
		if _, err := rom.ReadAt(original[:available], offset+pos); err != nil {
			return false, ErrInvalid
		}
		clear(original[available:n])
		if _, err := save.ReadAt(current[:n], pos); err != nil {
			return false, ErrInvalid
		}
		if !bytes.Equal(original[:n], current[:n]) {
			return true, nil
		}
		pos += n
	}
	return false, nil
}
