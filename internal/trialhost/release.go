package trialhost

import (
	"context"
	"os/exec"
	"strings"

	"github.com/NickBevers/iglo-games/internal/runner"
)

// RetroArch 1.22.2 and Dolphin 2609 MainWindow.cpp, checked 2026-12-21.
// Both handle TERM as an orderly exit. Signal the emulator only, leaving
// the AppImage parent, Sway, audio and Wolf alive until its saves close.
// Azahar 2127.1.1 and RetroArch 1.22.2, checked 2027-01-01. The first
// TERM makes X11 report quit. Like Select plus Start this reaches
// retro_unload_game, which calls System::Shutdown.
// Docker exec targets a verified immutable container as the emulator UID.
// Arguments from the library are data, never interpolated into the script.
const orderlyStop = `set -eu
for attempt in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
    count=0
    for p in /proc/[0-9]*; do
        grep -Fxqs -- "$1" "$p/comm" || continue
        tr '\000' '\n' < "$p/cmdline" | grep -Fxq -- "$2" || continue
        count=$((count+1))
        pid=${p##*/}
    done
    if test "$count" = 1; then
        kill -TERM "$pid"
        exit 0
    fi
    test "$count" = 0 || exit 1
    sleep .25
done
exit 1`

func stopArgs(id string, game runner.Game) []string {
	if !objectID.MatchString(id) || !game.Supported() {
		return nil
	}
	name, arg := "retroarch", "/library/"+string(game)
	if strings.HasPrefix(string(game), "roms/gc/") {
		name, arg = "dolphin-emu", "--exec="+arg
	}
	return []string{"--host=unix:///var/run/docker.sock", "exec", "--user", "1000:1000", id, "/bin/sh", "-ec", orderlyStop, "iglo-release", name, arg}
}

func stopGame(ctx context.Context, id string, game runner.Game) error {
	args := stopArgs(id, game)
	if args == nil {
		return runner.ErrHost
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/docker", args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/root"}
	if cmd.Run() != nil {
		return runner.ErrHost
	}
	return nil
}
