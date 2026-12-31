package runner

import (
	"context"
	"os"
	"path/filepath"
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
