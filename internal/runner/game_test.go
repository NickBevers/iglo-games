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

func libraryFixture(t *testing.T) Config {
	t.Helper()
	c := fixture(t)
	c.Cores = filepath.Dir(c.Core)
	c.Dolphin = c.Cores + "/dolphin-emu.AppImage"
	for _, core := range []string{"gambatte_libretro.so", "mupen64plus_next_libretro.so", "melondsds_libretro.so"} {
		check(t, os.WriteFile(filepath.Join(c.Cores, core), nil, 0600))
	}
	check(t, os.WriteFile(c.Dolphin, []byte(`#!/bin/sh
set -eu
test "$HOME/.config" = "$XDG_CONFIG_HOME"
test "$HOME/.local/share" = "$XDG_DATA_HOME"
test "$HOME/.cache" = "$XDG_CACHE_HOME"
test -f "${3#--exec=}"
printf '%s\n' "$@" > "$HOME/args"
`), 0700))
	return c
}

func addGame(t *testing.T, c Config, rom Game) {
	t.Helper()
	path := filepath.Join(c.Library, string(rom))
	check(t, os.MkdirAll(filepath.Dir(path), 0700))
	var content []byte
	if strings.HasPrefix(string(rom), "roms/n64/") {
		content = make([]byte, 4096)
		copy(content, []byte{0x80, 0x37, 0x12, 0x40})
	}
	check(t, os.WriteFile(path, content, 0600))
}

func TestRunGame(t *testing.T) {
	c := libraryFixture(t)
	check(t, os.WriteFile(c.Profile+"/saves/test.srm", []byte("saved"), 0600))
	for _, tc := range []struct {
		rom  Game
		core string
	}{
		{"roms/gb/First.gb", "gambatte_libretro.so"},
		{"roms/gbc/Second.GBC", "gambatte_libretro.so"},
		{Game(game), "mgba_libretro.so"},
		{"roms/nds/Platinum (USA).NDS", "melondsds_libretro.so"},
		{"roms/nds/Platinum (USA).ids", "melondsds_libretro.so"},
		{"roms/n64/Third.z64", "mupen64plus_next_libretro.so"},
		{"roms/n64/Third.V64", "mupen64plus_next_libretro.so"},
		{"roms/n64/Third.n64", "mupen64plus_next_libretro.so"},
		{"roms/n64/Third.bin", "mupen64plus_next_libretro.so"},
		{"roms/gc/-A $(echo hi) ; 'game'.RvZ", ""},
	} {
		t.Run(string(tc.rom), func(t *testing.T) {
			addGame(t, c, tc.rom)
			config := c
			path := filepath.Join(c.Library, string(tc.rom))
			want := []string{"--config", c.Profile + "/.config/retroarch/retroarch.cfg", "-L", filepath.Join(c.Cores, tc.core), path}
			if tc.core == "" {
				config.RetroArch, config.Cores = "", ""
				want = []string{"--appimage-extract-and-run", "--batch", "--exec=" + path}
			} else {
				config.Dolphin = ""
			}
			check(t, config.RunGame(t.Context(), tc.rom))
			args, err := os.ReadFile(c.Profile + "/args")
			check(t, err)
			if tc.core == "gambatte_libretro.so" {
				config, err := os.ReadFile(c.Profile + "/override")
				check(t, err)
				if string(config) != gameBoyConfig || !strings.Contains(string(config), `sort_savefiles_by_content_enable = "true"`) {
					t.Fatal("missing save separation")
				}
				lines := strings.Split(strings.TrimSpace(string(args)), "\n")
				if len(lines) != 7 || filepath.Dir(lines[6]) != c.Profile || regular(lines[6]) {
					t.Fatal("temporary override was missing or retained")
				}
				want = append(want, "--appendconfig", lines[6])
			}
			if tc.core == "melondsds_libretro.so" {
				config, err := os.ReadFile(c.Profile + "/override")
				check(t, err)
				directory := filepath.Join(c.Profile, "saves", strings.ToLower(filepath.Ext(path)[1:]))
				if !strings.Contains(string(config), "savefile_directory = "+strconv.Quote(directory)) {
					t.Fatalf("wrong DS save directory: %s", config)
				}
				lines := strings.Split(strings.TrimSpace(string(args)), "\n")
				if len(lines) != 7 || filepath.Dir(lines[6]) != c.Profile || regular(lines[6]) {
					t.Fatal("temporary override was missing or retained")
				}
				want = append(want, "--appendconfig", lines[6])
			}
			folder := map[emulator]string{
				gambatte: filepath.Join(filepath.Base(filepath.Dir(path)), "Gambatte"),
				mgba:     "mGBA",
				mupen:    "Mupen64Plus-Next",
				melonDS:  strings.ToLower(filepath.Ext(path)[1:]),
			}[tc.rom.emulator()]
			save := ""
			if folder != "" {
				save = filepath.Join("saves", folder, strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))+".srm")
			}
			if got := tc.rom.SavePath(""); got != save {
				t.Fatalf("save path %q, want %q", got, save)
			}
			if string(args) != strings.Join(want, "\n")+"\n" {
				t.Fatalf("arguments %q", args)
			}
		})
	}
}

func TestRunGameRejectsInvalidSelection(t *testing.T) {
	c := libraryFixture(t)
	addGame(t, c, "roms/gc/Game.rvz")
	check(t, os.Symlink(c.Core, c.Library+"/roms/gc/link.rvz"))
	check(t, os.Symlink("gc", c.Library+"/roms/n64"))
	for _, rom := range []Game{
		"/roms/gc/Game.rvz", "roms/gc//Game.rvz", "roms/gc/sub/Game.rvz",
		"roms/gc/../gc/Game.rvz", "roms/gc/a#b.rvz", "roms/gc/a\tb.rvz",
		"roms/gc/a\\b.rvz", "roms/gc/.hidden.rvz", "roms/gc/\xff.rvz",
		"roms/gc/a.sh", "roms/gc/a.elf", "roms/gc/a.m3u", "roms/gc/a.zip",
		"roms/gbc/a.gb", "roms/gb/a.gbc", "roms/gba/a.bin", "roms/n64/a.rvz",
		"roms/ngc/a.rvz", "roms/gc.rvz/noextension", "roms/gc/a.rvz\n", "roms/gb/" + Game(strings.Repeat("x", 253)) + ".gb",
	} {
		if rom.Supported() || c.RunGame(t.Context(), rom) != ErrMissing {
			t.Errorf("accepted %q", rom)
		}
	}
	addGame(t, c, "roms/gc/Game.z64")
	for _, rom := range []Game{"roms/gc/link.rvz", "roms/n64/Game.z64", "roms/gc/missing.rvz"} {
		if rom.Valid(c.Library) || c.RunGame(t.Context(), rom) != ErrMissing {
			t.Errorf("accepted %q", rom)
		}
	}
	if err := c.Run(t.Context(), "roms/gc/Game.rvz"); err != ErrMissing {
		t.Fatalf("GBA trial accepted another console: %v", err)
	}
	if regular(c.Profile + "/args") {
		t.Fatal("emulator ran")
	}
}

func TestRunGameMissingRuntime(t *testing.T) {
	c := libraryFixture(t)
	c.Cores = c.Profile
	if err := c.RunGame(t.Context(), Game(game)); err != ErrCore {
		t.Fatalf("missing core: %v", err)
	}
	c.Cores = "relative"
	if err := c.RunGame(t.Context(), Game(game)); err != ErrHost {
		t.Fatalf("untrusted path: %v", err)
	}
	const gc Game = "roms/gc/Game.rvz"
	addGame(t, c, gc)
	c.Dolphin = c.Profile + "/missing"
	if err := c.RunGame(t.Context(), gc); err != ErrHost {
		t.Fatalf("missing Dolphin: %v", err)
	}
}

func TestCartridge(t *testing.T) {
	c := libraryFixture(t)
	const rom Game = "roms/n64/Test.bin"
	addGame(t, c, rom)
	for _, tc := range []struct {
		header [4]byte
		size   int
		want   bool
	}{
		{[4]byte{0x80, 0x37, 0x12, 0x40}, 4096, true},
		{[4]byte{0x37, 0x80, 0x40, 0x12}, 4098, true},
		{[4]byte{0x40, 0x12, 0x37, 0x80}, 4096, true},
		{[4]byte{0x37, 0x80, 0x40, 0x12}, 4097, false},
		{[4]byte{0x40, 0x12, 0x37, 0x80}, 4098, false},
		{[4]byte{0x80, 0x37, 0x12, 0x40}, 4095, false},
		{[4]byte{}, 4096, false},
	} {
		content := make([]byte, tc.size)
		copy(content, tc.header[:])
		check(t, os.WriteFile(filepath.Join(c.Library, string(rom)), content, 0600))
		if rom.Valid(c.Library) != tc.want {
			t.Errorf("header %x and size %d want %t", tc.header, tc.size, tc.want)
		}
	}
	if err := c.RunGame(t.Context(), rom); err != ErrMissing {
		t.Fatalf("invalid cartridge: %v", err)
	}
}

func TestDolphinGroupShutdown(t *testing.T) {
	c := libraryFixture(t)
	const rom Game = "roms/gc/Trial.rvz"
	addGame(t, c, rom)
	check(t, os.WriteFile(c.Dolphin, []byte(`#!/bin/sh
set -eu
trap 'wait "$helper"; exit 0' TERM
(
    trap 'touch "$HOME/stopped"; exit 0' TERM
    touch "$HOME/helper"
    for i in 1 2 3 4 5; do sleep 1; done
    exit 1
) &
helper=$!
wait "$helper"
`), 0700))

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- c.RunGame(ctx, rom) }()
	for !regular(c.Profile + "/helper") {
		select {
		case err := <-done:
			t.Fatalf("early exit %v", err)
		case <-ctx.Done():
			t.Fatal("Dolphin helper did not start")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	check(t, <-done)
	if !regular(c.Profile + "/stopped") {
		t.Fatal("helper did not receive shutdown request")
	}
}

func TestFailedGameBoyLaunch(t *testing.T) {
	c := libraryFixture(t)
	const rom Game = "roms/gb/Trial.gb"
	addGame(t, c, rom)
	check(t, os.Chmod(c.RetroArch, 0600))
	if err := c.RunGame(t.Context(), rom); err != ErrHost {
		t.Fatalf("non executable runner: %v", err)
	}
	files, err := filepath.Glob(c.Profile + "/.iglo-gambatte-*.cfg")
	check(t, err)
	if len(files) > 0 {
		t.Fatal("retained temporary override")
	}
}

func TestEventSavePaths(t *testing.T) {
	c := libraryFixture(t)
	c.Save = "event"
	main := c.Profile + "/saves/test.srm"
	check(t, os.WriteFile(main, []byte("saved"), 0600))
	before, err := os.Stat(main)
	check(t, err)
	dir := c.Profile + "/event-saves"
	check(t, os.MkdirAll(dir+"/nds", 0700))
	check(t, os.WriteFile(dir+"/nds/test.srm", []byte("copy"), 0600))
	for rom, folder := range map[Game]string{
		"roms/nds/test.nds":    "nds",
		"roms/gba/advance.gba": "mGBA",
		"roms/gb/gray.gb":      "gb/Gambatte",
		"roms/gbc/color.gbc":   "gbc/Gambatte",
		"roms/n64/kart.z64":    "Mupen64Plus-Next",
	} {
		addGame(t, c, rom)
		name := filepath.Base(string(rom))
		path := filepath.Join(dir, folder, strings.TrimSuffix(name, filepath.Ext(name))+".srm")
		if filepath.Join(c.Profile, rom.SavePath("event")) != path {
			t.Fatal(rom, path)
		}
		if folder != "nds" {
			check(t, os.MkdirAll(filepath.Dir(path), 0700))
			if c.RunGame(t.Context(), rom) == nil {
				t.Error("accepted missing save", rom)
			}
			check(t, os.WriteFile(path, []byte("copy"), 0600))
		}
		check(t, c.RunGame(t.Context(), rom))
		data, err := os.ReadFile(c.Profile + "/override")
		check(t, err)
		for key, value := range map[string]bool{
			"auto_overrides_enable": false, "savefiles_in_content_dir": false, "savestates_in_content_dir": false, "config_save_on_exit": false,
			"sort_savefiles_enable": folder != "nds", "sort_savestates_enable": folder != "nds",
			"sort_savefiles_by_content_enable": rom.emulator() == gambatte, "sort_savestates_by_content_enable": rom.emulator() == gambatte,
		} {
			if !strings.Contains(string(data), key+" = "+strconv.Quote(strconv.FormatBool(value))+"\n") {
				t.Errorf("%s missing %s", rom, key)
			}
		}
		target := dir
		if rom.emulator() == melonDS {
			target += "/nds"
		}
		for _, key := range []string{"savefile_directory", "savestate_directory"} {
			if !strings.Contains(string(data), key+" = "+strconv.Quote(target)) {
				t.Fatal(string(data))
			}
		}
	}
	check(t, os.Rename(dir+"/nds/test.srm", dir+"/test.srm"))
	if c.RunGame(t.Context(), "roms/nds/test.nds") == nil {
		t.Fatal("wrong directory")
	}
	check(t, os.Rename(dir+"/test.srm", dir+"/nds/test.srm"))
	session, err := c.newSession("roms/nds/test.nds", c.Core)
	check(t, err)
	defer session.close()
	files, err := session.candidates(t.Context(), "test.srm")
	check(t, err)
	if len(files) != 1 || files["event-saves/nds/test.srm"] == nil {
		t.Fatal(files)
	}
	after, err := os.Stat(main)
	check(t, err)
	if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("main save touched")
	}
	check(t, os.Symlink(main, dir+"/nds/test.state"))
	if c.RunGame(t.Context(), "roms/nds/test.nds") == nil {
		t.Fatal("accepted alias")
	}
}
