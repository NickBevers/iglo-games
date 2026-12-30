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

// RetroArch opens battery files for writing. Reject aliases before launch.
func (c Config) checkEventTree() error {
	return filepath.WalkDir(filepath.Join(c.Profile, c.saveTree()), func(_ string, e fs.DirEntry, err error) error {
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
	})
}
