package runner

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// RetroArch v1.22.2 configuration.c and a disposable Platinum launch on
// ES-DE b718b0a0782a were checked 2026-12-22. Use directory settings rather
// than --save, which RetroArch can redirect into its default directory.
func (c Config) dsConfig(content string) (string, error) {
	if strings.ContainsAny(c.Profile, "\\\"") {
		return "", ErrHost
	}
	parent := filepath.Join(c.Profile, c.saveTree())
	dir := filepath.Join(parent, strings.ToLower(filepath.Ext(content)[1:]))
	if c.Save == "event" {
		dir = filepath.Join(parent, "nds")
	}
	for _, path := range []string{parent, dir} {
		if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
			return "", ErrHost
		}
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() {
			return "", ErrHost
		}
	}
	return fmt.Sprintf(`savefile_directory = "%s"
savestate_directory = "%s"
sort_savefiles_enable = "false"
sort_savestates_enable = "false"
sort_savefiles_by_content_enable = "false"
sort_savestates_by_content_enable = "false"
`, dir, dir), nil
}

func (c Config) saveTree() string {
	if c.Save == "event" {
		return "event-saves"
	}
	return "saves"
}

func eventConfig(emu emulator) string {
	settings := `auto_overrides_enable = "false"
savefiles_in_content_dir = "false"
savestates_in_content_dir = "false"
config_save_on_exit = "false"
`
	// dsConfig sets all four flags. gameBoyConfig enables content sorting.
	if emu != melonDS {
		settings += `sort_savefiles_enable = "true"
sort_savestates_enable = "true"
`
		if emu != gambatte {
			settings += `sort_savefiles_by_content_enable = "false"
sort_savestates_by_content_enable = "false"
`
		}
	}
	return settings
}

// RetroArch opens battery files for writing. Reject aliases before launch.
func (c Config) checkEventTree(rom Game, emu emulator) error {
	root := filepath.Join(c.Profile, c.saveTree())
	if err := filepath.WalkDir(root, func(_ string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			return nil
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 {
			return ErrHost
		}
		return nil
	}); err != nil {
		return err
	}
	// RetroArch runloop.c appends the content folder before the core name.
	dir := "nds"
	switch emu {
	case mgba:
		dir = "mGBA"
	case mupen:
		dir = "Mupen64Plus-Next"
	case gambatte:
		dir = filepath.Join(filepath.Base(filepath.Dir(string(rom))), "Gambatte")
	}
	name := filepath.Base(string(rom))
	info, err := os.Lstat(filepath.Join(root, dir, strings.TrimSuffix(name, filepath.Ext(name))+".srm"))
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return ErrMissing
	}
	return nil
}
