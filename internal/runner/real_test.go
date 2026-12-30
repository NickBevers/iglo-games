package runner

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
)

// TestRealRetroArch runs the patched emulator with a made-up game. The other
// tests use a stand-in, which can't show that the real one accepts a command.
// Set IGLO_REAL_RETROARCH and IGLO_REAL_MGBA to the Linux files. No info file
// lies beside the core, as on the host.
func TestRealRetroArch(t *testing.T) {
	bin, core := os.Getenv("IGLO_REAL_RETROARCH"), os.Getenv("IGLO_REAL_MGBA")
	if bin == "" || core == "" {
		t.Skip("needs a real RetroArch and mGBA core")
	}
	for _, save := range []string{"", "event"} {
		t.Run("save "+save, func(t *testing.T) { realSession(t, bin, core, save) })
	}
}

func realSession(t *testing.T, bin, core, save string) {
	c := fixture(t)
	t.Setenv("LIBRETRO_DIRECTORY", t.TempDir()) // no installed info files
	c.CheckpointRetroArch, c.Core, c.Save, c.AutoSave = bin, core, save, true
	c.timing = sessionTiming{4 * time.Second, 5 * time.Second, 20 * time.Second, time.Second}

	// Branch over the header, then loop. The string selects battery memory.
	rom := make([]byte, 0x8000)
	binary.LittleEndian.PutUint32(rom, 0xEA00002E)
	copy(rom[0xA0:], "IGLOTEST")
	rom[0xB2] = 0x96
	binary.LittleEndian.PutUint32(rom[0xC0:], 0xEAFFFFFE)
	copy(rom[0x100:], "SRAM_V113")
	check(t, os.WriteFile(filepath.Join(c.Library, string(game)), rom, 0600))

	config := c.Profile + "/.config/retroarch/retroarch.cfg"
	check(t, os.MkdirAll(filepath.Dir(config), 0700))
	var settings strings.Builder
	for _, kind := range []string{"savefile", "savestate"} {
		settings.WriteString(kind + "_directory = \"" + c.Profile + "/saves\"\nsort_" + kind + "s_enable = \"true\"\n")
	}
	for _, driver := range []string{"video", "audio", "input", "input_joypad", "menu"} {
		settings.WriteString(driver + "_driver = \"null\"\n")
	}
	check(t, os.WriteFile(config, []byte(settings.String()), 0600))

	battery := make([]byte, 32768)
	copy(battery, "player")
	srm := c.Profile + "/" + c.saveTree() + "/mGBA/" + testStem + ".srm"
	check(t, os.MkdirAll(filepath.Dir(srm), 0700))
	check(t, os.WriteFile(srm, battery, 0600))

	started, done := make(chan *Session, 1), make(chan error, 1)
	c.OnSession = func(s *Session) { started <- s }
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { done <- c.Run(ctx, game) }()
	var s *Session
	select {
	case s = <-started:
	case err := <-done:
		t.Fatal("early exit", err)
	case <-time.After(30 * time.Second):
		t.Fatal("no session")
	}
	// The emulator reads no commands until the game has started.
	begin := time.Now()
	_, err := s.SetPaused(ctx, true)
	for err != nil && time.Since(begin) < 30*time.Second {
		_, err = s.SetPaused(ctx, true)
	}
	check(t, err)
	t.Log("paused after", time.Since(begin).Round(time.Millisecond))
	manual, err := s.Save(ctx, "Real")
	check(t, err)
	check(t, s.Load(ctx, manual.ID))
	_, err = s.SetPaused(ctx, false)
	check(t, err)
	auto := 0
	for end := time.Now().Add(40 * time.Second); auto < 2 && time.Now().Before(end); time.Sleep(time.Second) {
		list, err := s.List(ctx)
		check(t, err)
		auto = 0
		for _, e := range list {
			if e.Kind == checkpoint.Auto {
				auto++
			}
		}
	}
	if auto < 2 {
		t.Fatal("automatic checkpoints:", auto)
	}
	select {
	case err := <-done:
		t.Fatal("the emulator stopped", err)
	default:
	}
	cancel()
	check(t, <-done)
	got, err := os.ReadFile(srm)
	check(t, err)
	if len(got) < len(battery) || string(got[:6]) != "player" {
		t.Fatal("the battery save changed", len(got))
	}
}
