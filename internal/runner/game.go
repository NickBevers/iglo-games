package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Game is a path resolved by the trusted catalog. A TV sends only a game ID.
type Game string

type emulator string

// ES-DE 3.5.0 r52 in b718b0a0782a, checked 2026-12-21 against
// es_systems.xml, rom_launcher.sh and core info. Invoke each emulator
// directly. The image shell launcher evaluates text from the file name.
const (
	gambatte emulator = "gambatte_libretro.so"
	mgba     emulator = "mgba_libretro.so"
	melonDS  emulator = "melondsds_libretro.so"
	mupen    emulator = "mupen64plus_next_libretro.so"
	dolphin  emulator = "dolphin-emu.AppImage"
)

const (
	AzaharCore = "azahar_libretro.so"
	Snes9xCore = "snes9x_libretro.so"
	FCEUmmCore = "fceumm_libretro.so"
)

func (g Game) OptionalCore() string {
	switch core := g.CoreFile(); core {
	case AzaharCore, Snes9xCore, FCEUmmCore, string(melonDS):
		return core
	}
	return ""
}

func (g Game) CheckOptionalCore(dir string) error {
	if core := g.OptionalCore(); core != "" {
		if info, err := os.Lstat(filepath.Join(dir, core)); err != nil || !info.Mode().IsRegular() {
			return ErrCore
		}
	}
	return nil
}

func (g Game) emulator() emulator {
	path, ok := strings.CutPrefix(string(g), "roms/")
	system, name, found := strings.Cut(path, "/")
	if !ok || !found || len(name) > 255 || strings.HasPrefix(name, ".") ||
		!utf8.ValidString(name) || strings.ContainsAny(name, "/\\#") ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return ""
	}
	ext := filepath.Ext(name)
	if ext == "" {
		return ""
	}
	switch system + strings.ToLower(ext) {
	case "gb.gb", "gbc.gbc":
		return gambatte
	case "gba.gba":
		return mgba
	// melonDS DS core info lists nds|ids|dsi. The DSi mode needs
	// separate BIOS and NAND, so this DS profile exposes cartridges only.
	case "nds.nds", "nds.ids":
		return melonDS
	case "n64.z64", "n64.v64", "n64.n64", "n64.bin":
		return mupen
	case "snes.sfc":
		return Snes9xCore
	case "nes.nes", "fds.fds":
		return FCEUmmCore
	case "3ds.3ds":
		return AzaharCore
	case "gc.rvz":
		return dolphin
	}
	return ""
}

// Supported checks the system and format without touching the disk.
func (g Game) Supported() bool { return g.emulator() != "" }

// Valid requires a regular file under a stable read only library.
func (g Game) Valid(library string) bool {
	emu := g.emulator()
	if emu == "" {
		return false
	}
	root, err := os.OpenRoot(library)
	if err != nil {
		return false
	}
	defer root.Close()
	for _, dir := range []string{"roms", filepath.Dir(string(g))} {
		if info, err := root.Lstat(dir); err != nil || !info.IsDir() {
			return false
		}
	}
	info, err := root.Lstat(string(g))
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return emu != mupen || cartridge(root, string(g), info.Size())
}

// Mupen64Plus Next 8623e490a877, api/frontend.c and main/rom.c,
// checked 2026-12-21. Some .bin files are not cartridges. The core
// takes a signed int size and detects byte order from the first word.
func cartridge(root *os.Root, path string, size int64) bool {
	if size < 4096 || size > math.MaxInt32 {
		return false
	}
	file, err := root.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	var header [4]byte
	if _, err := io.ReadFull(file, header[:]); err != nil {
		return false
	}
	switch header {
	case [4]byte{0x80, 0x37, 0x12, 0x40}:
		return true
	case [4]byte{0x37, 0x80, 0x40, 0x12}:
		return size%2 == 0
	case [4]byte{0x40, 0x12, 0x37, 0x80}:
		return size%4 == 0
	}
	return false
}

func (g Game) CoreFile() string {
	if emu := g.emulator(); emu != dolphin {
		return string(emu)
	}
	return ""
}

func CoreVersion(path string) (string, error) {
	if !regular(path) {
		return "", ErrCore
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
