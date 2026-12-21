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

	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/trial"
)

func main() {
	var c runner.Config
	flag.StringVar(&c.RetroArch, "retroarch", "", "absolute path to RetroArch")
	flag.StringVar(&c.Core, "core", "", "absolute path to the mGBA core")
	flag.StringVar(&c.Library, "library", "", "absolute path to the stable read only library")
	flag.StringVar(&c.Profile, "profile", "", "absolute path to an isolated test home")
	rom := flag.String("rom", "", "catalog path under roms/gba")
	claim := flag.String("claim", "", "private trial socket instead of a fixed ROM")
	flag.Parse()
	if flag.NArg() != 0 || (*rom == "") == (*claim == "") {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	selection := runner.GBA(*rom)
	var err error
	if *claim != "" {
		request, cancel := context.WithTimeout(ctx, 30*time.Second)
		selection, err = trial.Receive(request, *claim, c.Library)
		cancel()
	}
	if err == nil {
		err = c.Run(ctx, selection)
	}
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
