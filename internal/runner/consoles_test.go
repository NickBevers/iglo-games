package runner

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestConsoleSavePaths(t *testing.T) {
	for _, tc := range []struct {
		rom           Game
		normal, event string
	}{
		{"roms/gb/Orb.gb", "saves/gb/Gambatte/Orb.srm", "event-saves/gb/Gambatte/Orb.srm"},
		{"roms/gbc/Orb.gbc", "saves/gbc/Gambatte/Orb.srm", "event-saves/gbc/Gambatte/Orb.srm"},
		{"roms/gba/Orb.gba", "saves/mGBA/Orb.srm", "event-saves/mGBA/Orb.srm"},
		{"roms/nds/Orb.nds", "saves/nds/Orb.srm", "event-saves/nds/Orb.srm"},
		{"roms/nds/Orb.IDS", "saves/ids/Orb.srm", "event-saves/nds/Orb.srm"},
		{"roms/n64/Orb.z64", "saves/Mupen64Plus-Next/Orb.srm", "event-saves/Mupen64Plus-Next/Orb.srm"},
		{"roms/3ds/Orb.3ds", "", ""},
		{"roms/gc/Orb.rvz", "", ""},
		{"roms/snes/Orb.SFC", "saves/snes/Snes9x/Orb.srm", "event-saves/snes/Snes9x/Orb.srm"},
		{"roms/nes/Orb.nes", "saves/nes/FCEUmm/Orb.srm", "event-saves/nes/FCEUmm/Orb.srm"},
	} {
		if normal, event := tc.rom.SavePath(""), tc.rom.SavePath("event"); normal != tc.normal || event != tc.event {
			t.Error(tc.rom, normal, event)
		}
	}
}

func TestCartridgeSession(t *testing.T) {
	for _, rom := range []Game{"roms/snes/Quartz Moon.sfc", "roms/nes/Quartz Moon.NES"} {
		for _, variant := range []string{"", "event"} {
			t.Run(string(rom)+"/"+variant, func(t *testing.T) {
				c := libraryFixture(t)
				addGame(t, c, rom)
				if err := c.RunGame(t.Context(), rom); err != ErrCore {
					t.Fatal(err)
				}
				c.AutoSave, c.Save = true, variant
				core := c.Cores + "/" + rom.CoreFile()
				check(t, os.WriteFile(core, []byte("core"), 0600))
				battery := c.Profile + "/" + rom.SavePath(variant)
				check(t, os.MkdirAll(filepath.Dir(battery), 0700))
				if variant == "event" {
					check(t, os.WriteFile(battery, []byte("local"), 0600))
				}
				check(t, os.WriteFile(c.Profile+"/"+c.saveTree()+"/Quartz Moon.srm", []byte("other"), 0600))
				t.Setenv("TEST_SLOT", strings.TrimSuffix(battery, ".srm")+".state")
				check(t, os.WriteFile(c.RetroArch, []byte(`#!/bin/sh
set -eu
if [ "$1" = "--features" ]; then
 printf 'Features:\nIglo checkpoint stdin v1\n'
 exit 0
fi
printf '%s\n' "$4" "$5" > "$HOME/args"
cp "$7" "$HOME/override"
trap 'exit 0' TERM
status=PLAYING
while read -r cmd; do
 case "$cmd" in
 GET_STATUS) echo "GET_STATUS $status GAME";;
 PAUSE_TOGGLE) if [ "$status" = PLAYING ]; then status=PAUSED; else status=PLAYING; fi;;
 "IGLO_CHECKPOINT_SAVE 1") echo state > "$TEST_SLOT.tmp"; mv "$TEST_SLOT.tmp" "$TEST_SLOT.iglo-auto";;
 "LOAD_STATE_SLOT 1000") test -s "${TEST_SLOT}1000"; echo "$cmd";;
 esac
done
`), 0700))
				ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
				defer cancel()
				menu := make(chan *Session, 1)
				c.Menu = func(_ context.Context, s *Session, _ context.CancelFunc) { menu <- s }
				done := make(chan error, 1)
				go func() { done <- c.RunGame(ctx, rom) }()
				var s *Session
				select {
				case s = <-menu:
				case err := <-done:
					t.Fatalf("early exit %v", err)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				paused, err := s.SetPaused(ctx, true)
				check(t, err)
				if !paused {
					t.Fatal("pause")
				}
				e, err := s.Save(ctx, "Quartz")
				check(t, err)
				check(t, s.Load(ctx, e.ID))
				check(t, s.Resume(ctx))
				cancel()
				check(t, <-done)
				wantBytes(t, c.Profile+"/args", core+"\n"+c.Library+"/"+string(rom)+"\n")
				settings, err := os.ReadFile(c.Profile + "/override")
				check(t, err)
				if !strings.Contains(string(settings), gameBoyConfig) || strings.Contains(string(settings), `sort_savefiles_by_content_enable = "false"`) {
					t.Fatal(string(settings))
				}
				backups, err := filepath.Glob(c.Profile + "/checkpoints/" + s.game + "/backups/*.srm")
				check(t, err)
				if variant == "" {
					if len(backups) != 0 {
						t.Fatal("backed up an unrelated battery", backups)
					}
					return
				}
				if len(backups) != 1 {
					t.Fatal(backups)
				}
				wantBytes(t, backups[0], "local")
			})
		}
	}
}

func TestFDSLaunch(t *testing.T) {
	c := libraryFixture(t)
	const rom Game = "roms/fds/Quartz Moon.FDS"
	addGame(t, c, rom)
	if rom.SavePath("") != "saves/fds/FCEUmm/Quartz Moon.srm" || rom.SavePath("event") != "" || Game("roms/nes/Reed.fds").Supported() || Game("roms/fds/Reed.nes").Supported() {
		t.Fatal("console isolation")
	}
	if err := c.RunGame(t.Context(), rom); err != ErrCore {
		t.Fatal(err)
	}
	check(t, os.WriteFile(c.Cores+"/"+FCEUmmCore, []byte("core"), 0600))
	dir := c.Library + "/bios/fds"
	check(t, os.MkdirAll(dir, 0700))
	for _, size := range []int{-1, 8191, 8192, 8193} {
		if size >= 0 {
			check(t, os.WriteFile(dir+"/disksys.rom", make([]byte, size), 0600))
		}
		if err := c.RunGame(t.Context(), rom); err != ErrBIOS {
			t.Fatal(size, err)
		}
	}
	if got := c.retroArchOverrides("roms/nes/Quartz Moon.nes"); got != gameBoyConfig {
		t.Fatal(got)
	}
	if got := c.retroArchOverrides(rom); got != gameBoyConfig+"systemfiles_in_content_dir = \"false\"\nsystem_directory = \""+dir+"\"\n" {
		t.Fatal(got)
	}
	c.Save = "event"
	if err := c.RunGame(t.Context(), rom); err != ErrHost {
		t.Fatal(err)
	}
}

func TestFDSBackups(t *testing.T) {
	c := libraryFixture(t)
	const rom Game = "roms/fds/Quartz Moon.fds"
	addGame(t, c, rom)
	disk := make([]byte, 65500)
	copy(disk[1:], "*NINTENDO-HVC*")
	check(t, os.WriteFile(c.Library+"/"+string(rom), disk, 0600))
	core := c.Cores + "/" + FCEUmmCore
	check(t, os.WriteFile(core, []byte("core"), 0600))
	s, err := c.newSession(rom, core)
	check(t, err)
	defer s.close()
	if s.tree != "saves/fds/FCEUmm" {
		t.Fatal(s.tree)
	}
	check(t, os.MkdirAll(c.Profile+"/"+s.tree, 0700))
	dir := c.Profile + "/checkpoints/" + s.game
	check(t, os.MkdirAll(dir, 0700))
	for i, want := range []int{0, 1, 1, 1} {
		if i == 1 || i == 3 {
			disk[len(disk)-1] ^= 1
		}
		check(t, os.WriteFile(c.Profile+"/"+rom.SavePath(""), disk, 0600))
		check(t, s.backups(t.Context()))
		matches, err := filepath.Glob(dir + "/backups/*.srm")
		check(t, err)
		if len(matches) != want {
			t.Fatal(i, matches)
		}
		if i == 1 {
			wantBytes(t, matches[0], string(disk))
		}
	}
}

func TestFDSRemap(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile("../../scripts/" + name)
		check(t, err)
		return string(b)
	}
	// RetroArch 1.22.2 configuration.c:6146, input_driver.c:6316, checked 2027-01-01.
	// Remapping replaces the physical input. No output may target L2 or R2.
	ids := strings.Fields("b y select start up down left right a x l r l2 r2 l3 r3")
	mapping := map[string]int{}
	for i, key := range ids {
		mapping[key] = i
	}
	for _, line := range strings.Split(read("lab/controllers/fds.rmp"), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(strings.TrimPrefix(line, "input_player1_btn_"), " = ")
		if _, known := mapping[key]; !known || !ok {
			t.Fatal(line)
		}
		id, err := strconv.Atoi(strings.Trim(value, "\""))
		check(t, err)
		mapping[key] = id
	}
	for key, want := range map[string]int{"a": 8, "y": 0, "x": -1, "l": -1, "r": -1, "l2": 10, "r2": 11} {
		if mapping[key] != want {
			t.Fatal(key, mapping)
		}
	}
	for _, id := range mapping {
		if id == 12 || id == 13 {
			t.Fatal(mapping)
		}
	}
	pad := read("direct/Wolf-virtual-pad.cfg")
	cfg := read("direct/retroarch.cfg")
	for _, line := range []string{`input_a_btn = "0"`, `input_y_btn = "2"`, `input_l2_axis = "+2"`, `input_r2_axis = "+5"`} {
		if !strings.Contains(pad, line) {
			t.Fatal(line)
		}
	}
	if !strings.Contains(cfg, `input_enable_hotkey_btn = "6"`) || !strings.Contains(cfg, `input_exit_emulator_btn = "7"`) || strings.Contains(cfg, "_axis =") {
		t.Fatal(cfg)
	}
}

func TestAzaharLaunch(t *testing.T) {
	c := libraryFixture(t)
	const first Game = "roms/3ds/Fog Flower.3ds"
	const second Game = "roms/3ds/Stone Rain.3DS"
	addGame(t, c, first)
	addGame(t, c, second)
	c.AutoSave = true
	if err := c.RunGame(t.Context(), first); err != ErrCore {
		t.Fatal(err)
	}
	check(t, os.WriteFile(c.Cores+"/"+AzaharCore, nil, 0600))
	c.CheckpointRetroArch = c.Cores + "/patched"
	check(t, os.WriteFile(c.CheckpointRetroArch, []byte(`#!/bin/sh
set -eu
test "$4" = "$(dirname "$0")/azahar_libretro.so"
test "$6" = --appendconfig
cp "$7" "$HOME/override"
options=$(awk -F '"' '/^core_options_path / {print $2}' "$7")
dir=$(awk -F '"' '/^savefile_directory / {print $2}' "$7")
test -d "$dir/Azahar"
cp "$options" "$HOME/options"
echo changed > "$options"
if test -f "$dir/Azahar/progress"; then
    test "$(cat "$dir/Azahar/progress")" = "$5"
else
    echo "$5" > "$dir/Azahar/progress"
fi
`), 0700))
	c.OnSession = func(*Session) { t.Error("unexpected checkpoint session") }
	c.Checkpoint = "old"
	if err := c.RunGame(t.Context(), first); err != ErrNoSession {
		t.Fatal(err)
	}
	c.Checkpoint, c.Save = "", "event"
	if err := c.RunGame(t.Context(), first); err != ErrHost {
		t.Fatal(err)
	}
	c.Save = ""
	for _, rom := range []Game{first, second, first} {
		check(t, c.RunGame(t.Context(), rom))
		data, err := os.ReadFile(c.Profile + "/override")
		check(t, err)
		for _, line := range []string{
			`global_core_options = "true"`, `game_specific_options = "false"`,
			`config_save_on_exit = "false"`, `sort_savefiles_enable = "false"`,
			`sort_savefiles_by_content_enable = "false"`, `savestate_auto_save = "false"`,
			`savefile_directory = "` + c.Profile + "/saves/3ds/",
		} {
			if !strings.Contains(string(data), line) {
				t.Fatal(string(data))
			}
		}
		options, err := os.ReadFile(c.Profile + "/options")
		check(t, err)
		if string(options) != azaharOptions || strings.Contains(string(data), "stdin_cmd_enable") {
			t.Fatal(string(options), string(data))
		}
		for _, pattern := range []string{"/.iglo-*.cfg", "/.iglo-*.opt"} {
			if matches, err := filepath.Glob(c.Profile + pattern); err != nil || len(matches) > 0 {
				t.Fatal(matches, err)
			}
		}
	}
	if dirs, err := os.ReadDir(c.Profile + "/saves/3ds"); err != nil || len(dirs) != 2 {
		t.Fatal(dirs, err)
	}
}

func TestAzaharRemap(t *testing.T) {
	data, err := os.ReadFile("../../scripts/lab/controllers/Azahar.rmp")
	check(t, err)
	if string(data) != `input_player1_btn_a = "0"
input_player1_btn_b = "8"
` {
		t.Fatal(string(data))
	}
}

func TestAzaharReadOnlySave(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write through directory permissions")
	}
	c := libraryFixture(t)
	const rom Game = "roms/3ds/Fog Flower.3ds"
	addGame(t, c, rom)
	check(t, os.WriteFile(c.Cores+"/"+AzaharCore, nil, 0600))
	check(t, os.WriteFile(c.RetroArch, []byte("#!/bin/sh\ntouch \"$HOME/started\"\n"), 0700))
	_, err := c.azaharConfig(rom, "options")
	check(t, err)
	dirs, err := filepath.Glob(c.Profile + "/saves/3ds/*/Azahar")
	check(t, err)
	if len(dirs) != 1 {
		t.Fatal(dirs)
	}
	check(t, os.Chmod(dirs[0], 0500))
	if err := c.RunGame(t.Context(), rom); err != ErrHost {
		t.Error(err)
	}
	if _, err := os.Stat(c.Profile + "/started"); !os.IsNotExist(err) {
		t.Fatal("started emulator")
	}
}
