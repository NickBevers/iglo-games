package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
)

// Azahar 2127.1.1 core_settings.cpp, checked 2027-01-01.
// The default right stick also moves the C stick.
const azaharOptions = `citra_layout_option = "large_screen"
citra_large_screen_proportion = "2.00"
citra_resolution_factor = "3"
citra_graphics_api = "OpenGL"
citra_language_value = "English"
citra_analog_function = "touchscreen_pointer"
citra_use_libretro_save_path = "LibRetro Default"
`

// RetroArch 1.22.2 runloop.c, checked 2027-01-01. Use a fresh global
// file for this run. Game, folder and core files would take priority.
// Azahar adds its own folder. Give each ROM a separate virtual SD card.
func (c Config) azaharConfig(rom Game, options string) (string, error) {
	id, err := checkpoint.GameID(string(rom))
	if err != nil || strings.ContainsAny(c.Profile, "\\\"") || len(c.Profile)+len("/saves/3ds/"+id+"/Azahar") >= 2048 {
		return "", ErrHost
	}
	dir := c.Profile
	for _, part := range []string{"saves", "3ds", id, "Azahar"} {
		dir = filepath.Join(dir, part)
		if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
			return "", ErrHost
		}
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			return "", ErrHost
		}
	}
	probe, err := os.CreateTemp(dir, ".iglo-*")
	if err != nil {
		return "", ErrHost
	}
	closeErr := probe.Close()
	if err := os.Remove(probe.Name()); err != nil || closeErr != nil {
		return "", ErrHost
	}
	return fmt.Sprintf(`config_save_on_exit = "false"
video_driver = "gl"
auto_overrides_enable = "false"
auto_remaps_enable = "true"
remap_save_on_exit = "false"
game_specific_options = "false"
global_core_options = "true"
core_options_path = "%s"
savefile_directory = "%s"
savefiles_in_content_dir = "false"
sort_savefiles_enable = "false"
sort_savefiles_by_content_enable = "false"
savestate_auto_save = "false"
savestate_auto_load = "false"
quit_press_twice = "false"
`, options, filepath.Dir(dir)), nil
}
