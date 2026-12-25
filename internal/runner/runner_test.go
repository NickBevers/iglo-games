package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

const game GBA = "roms/gba/-First $(echo text) ; 'name'.GBA"

func fixture(t *testing.T) Config {
	t.Helper()
	dir := t.TempDir()
	c := Config{RetroArch: dir + "/retroarch", Core: dir + "/mgba_libretro.so", Profile: dir + "/test home", Library: dir + "/library"}
	for _, d := range []string{c.Profile + "/.config/retroarch", c.Profile + "/saves", c.Library + "/roms/gba"} {
		check(t, os.MkdirAll(d, 0700))
	}
	for _, p := range []string{c.Core, c.Profile + "/.config/retroarch/retroarch.cfg", filepath.Join(c.Library, string(game))} {
		check(t, os.WriteFile(p, []byte("fixture"), 0600))
	}
	check(t, os.WriteFile(c.RetroArch, []byte(`#!/bin/sh
set -eu
test "$HOME/.config" = "$XDG_CONFIG_HOME"
test "$2" = "$HOME/.config/retroarch/retroarch.cfg"
test -f "$4"
test -f "$5"
if [ "$#" = 7 ]; then
    test "$6" = "--appendconfig"
    cp "$7" "$HOME/override"
fi
printf '%s\n' "$@" > "$HOME/args"
if test -f "$HOME/saves/test.srm"; then
    test "$(cat "$HOME/saves/test.srm")" = saved
    exit 0
fi
trap 'echo saved > "$HOME/saves/test.srm"; exit 0' TERM
touch "$HOME/ready"
while true; do sleep 0.05; done
`), 0700))
	return c
}

func TestRun(t *testing.T) {
	c := libraryFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx, game) }()
	for !regular(c.Profile + "/ready") {
		select {
		case err := <-done:
			t.Fatalf("early exit %v", err)
		case <-ctx.Done():
			t.Fatal("emulator did not start")
		case <-time.After(10 * time.Millisecond):
		}
	}
	args, err := os.ReadFile(c.Profile + "/args")
	check(t, err)
	want := strings.Join([]string{"--config", c.Profile + "/.config/retroarch/retroarch.cfg", "-L", c.Core, filepath.Join(c.Library, string(game)), ""}, "\n")
	if string(args) != want {
		t.Fatalf("arguments %q", args)
	}
	if err := c.Run(ctx, game); err != ErrBusy {
		t.Fatalf("second writer %v", err)
	}
	const gc Game = "roms/gc/Test.rvz"
	addGame(t, c, gc)
	if err := c.RunGame(ctx, gc); err != ErrBusy {
		t.Fatalf("concurrent Dolphin writer %v", err)
	}
	cancel()
	check(t, <-done)
	if !regular(c.Profile + "/saves/test.srm") {
		t.Fatal("missing save after SIGTERM")
	}
	again, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	check(t, c.Run(again, game))
}

func TestRejectROM(t *testing.T) {
	c := fixture(t)
	dir := c.Library + "/roms/gba/"
	check(t, os.Symlink(c.Core, dir+"link.gba"))
	check(t, os.Mkdir(dir+"dir.gba", 0700))
	check(t, syscall.Mkfifo(dir+"pipe.gba", 0600))
	for _, name := range []string{"", "../x.gba", "bad.gb", ".gba", "dir.gba", "link.gba", "pipe.gba", "a#b.gba", "a\nb.gba", "a\\b.gba", strings.Repeat("x", 252) + ".gba"} {
		if err := c.Run(t.Context(), GBA("roms/gba/"+name)); err != ErrMissing {
			t.Errorf("%q returned %v", name, err)
		}
	}
	check(t, os.Rename(c.Library+"/roms/gba", c.Library+"/other"))
	check(t, os.Symlink("../other", c.Library+"/roms/gba"))
	if err := c.Run(t.Context(), game); err != ErrMissing {
		t.Fatal(err)
	}
}

func TestFailedLaunch(t *testing.T) {
	c := fixture(t)
	bad := c
	bad.Core += "-missing"
	if err := bad.Run(t.Context(), game); err != ErrCore {
		t.Fatal(err)
	}
	bad = c
	bad.RetroArch = "retroarch"
	if err := bad.Run(t.Context(), game); err != ErrHost {
		t.Fatal(err)
	}
	check(t, os.Chmod(c.RetroArch, 0600))
	if err := c.Run(t.Context(), game); err != ErrHost {
		t.Fatal(err)
	}
	check(t, os.WriteFile(c.RetroArch, []byte("#!/bin/sh\nexit 1\n"), 0700))
	check(t, os.Chmod(c.RetroArch, 0700))
	if err := c.Run(t.Context(), game); err != ErrEmulator {
		t.Fatal(err)
	}
}
