package runner

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
)

var ErrBIOS = errors.New("fds_bios_missing_or_invalid")

func (g Game) IsFDS() bool { return strings.HasPrefix(string(g), "roms/fds/") }

// FCEUmm dac51b8e48af, general.c, fds.c and drivers/libretro/libretro.c,
// checked 2027-01-01. The core reads 8192 bytes from its base directory.
func (g Game) CheckBIOS(library string) error {
	if !g.IsFDS() {
		return nil
	}
	if !hostPath(library) || strings.ContainsAny(library, "\\\"") || len(filepath.Join(library, "bios/fds")) >= 2048 {
		return ErrHost
	}
	root, err := os.OpenRoot(library)
	if err != nil {
		return ErrBIOS
	}
	defer root.Close()
	// The supervisor is root and the runner is not, so others must read it.
	for _, dir := range []string{"bios", "bios/fds"} {
		if info, err := root.Lstat(dir); err != nil || !info.IsDir() || info.Mode().Perm()&5 != 5 {
			return ErrBIOS
		}
	}
	const file = "bios/fds/disksys.rom"
	if info, err := root.Lstat(file); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&4 == 0 || info.Size() != 8192 {
		return ErrBIOS
	}
	data, err := root.ReadFile(file)
	if err != nil {
		return ErrBIOS
	}
	// Identify the expected BIOS in the trusted library.
	sum := md5.Sum(data)
	if hex.EncodeToString(sum[:]) != "ca30b50f880eb660a320674ed365ef7a" {
		return ErrBIOS
	}
	return nil
}

// RetroArch 1.22.2 configuration.c and runloop.c, checked 2027-01-01.
// GET_SYSTEM_DIRECTORY otherwise can fall back to the content directory.
func fdsConfig(library string) string {
	return "systemfiles_in_content_dir = \"false\"\nsystem_directory = \"" + filepath.Join(library, "bios/fds") + "\"\n"
}

func (g Game) DiskImage(library string) *checkpoint.DiskImage {
	if !g.IsFDS() {
		return nil
	}
	return &checkpoint.DiskImage{Library: library, ROM: string(g)}
}
