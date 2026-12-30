package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// RetroArch v1.22.2 configuration.c and a disposable Platinum launch on
// ES-DE b718b0a0782a were checked 2026-12-22. Use directory settings rather
// than --save, which RetroArch can redirect into its default directory.
func (c Config) dsConfig(content string) (string, error) {
	if strings.ContainsAny(c.Profile, "\\\"") {
		return "", ErrHost
	}
	parent := filepath.Join(c.Profile, "saves")
	dir := filepath.Join(parent, strings.ToLower(filepath.Ext(content)[1:]))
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
