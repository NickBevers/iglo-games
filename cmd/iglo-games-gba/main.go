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

	"github.com/NickBevers/iglo-games/internal/runner"
)

func main() {
	var c runner.Config
	flag.StringVar(&c.RetroArch, "retroarch", "", "absolute path to RetroArch")
	flag.StringVar(&c.Core, "core", "", "absolute path to the mGBA core")
	flag.StringVar(&c.Library, "library", "", "absolute path to the stable read only library")
	flag.StringVar(&c.Profile, "profile", "", "absolute path to an isolated test home")
	rom := flag.String("rom", "", "catalog path under roms/gba")
	flag.Parse()
	if flag.NArg() != 0 || *rom == "" {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := c.Run(ctx, runner.GBA(*rom))
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
