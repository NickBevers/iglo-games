// Command iglo-games-gba is for a trusted operator on an isolated test host.
// Never populate flags from a TV request or a Wolf event.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/NickBevers/iglo-games/internal/gamemenu"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/trial"
)

func main() {
	var c runner.Config
	c.Menu = func(ctx context.Context, s *runner.Session, quit context.CancelFunc) { gamemenu.Run(ctx, s, quit) }
	flag.StringVar(&c.RetroArch, "retroarch", "", "absolute path to RetroArch")
	flag.StringVar(&c.CheckpointRetroArch, "checkpoint-retroarch", "", "optional trusted RetroArch binary for checkpoint-enabled games")
	flag.StringVar(&c.Core, "core", "", "absolute path to the mGBA core")
	flag.StringVar(&c.Cores, "cores", "", "trusted core directory for the full library")
	flag.StringVar(&c.Dolphin, "dolphin", "/Applications/dolphin-emu.AppImage", "path to the standalone Dolphin AppImage")
	flag.StringVar(&c.Library, "library", "", "absolute path to the stable read only library")
	flag.StringVar(&c.Profile, "profile", "", "absolute path to an isolated test home")
	flag.BoolVar(&c.AutoSave, "auto-save", false, "save periodic checkpoints for a fixed operator-selected game")
	rom := flag.String("rom", "", "catalog path under roms")
	claim := flag.String("claim", "", "private trial socket instead of a fixed ROM")
	flag.Parse()
	if flag.NArg() != 0 || (*rom == "") == (*claim == "") || (c.Core == "") == (c.Cores == "") || (c.AutoSave && *claim != "") {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	selection := runner.Game(*rom)
	var err error
	var control *trial.Control
	if *claim != "" {
		request, cancel := context.WithTimeout(ctx, 30*time.Second)
		selection, c.Checkpoint, control, err = trial.ReceiveSession(request, *claim, c.Library, &c.Save)
		cancel()
		if control != nil {
			c.AutoSave = true
			c.OnSession = control.OnSession
			go control.Serve(ctx)
		}
	}
	if err == nil {
		if c.Cores != "" {
			err = c.RunGame(ctx, selection)
		} else {
			err = c.Run(ctx, runner.GBA(selection))
		}
	}
	if control != nil {
		control.Close()
	}
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Game launch failed.")
		os.Exit(1)
	}
}
