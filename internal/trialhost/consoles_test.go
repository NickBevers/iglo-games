package trialhost

import (
	"os"
	"slices"
	"testing"

	"github.com/NickBevers/iglo-games/internal/events"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/savefile"
)

func TestCartridgeHistory(t *testing.T) {
	dir := replayDir(t)
	var want []string
	for _, rom := range []runner.Game{"roms/snes/Quartz Moon.sfc", "roms/nes/Quartz Moon.nes"} {
		s, ids := versionFixture(t, rom)
		s.historyDir = dir
		s.record("one", ids[0], "")
		s.record("one", ids[0], "event")
		want = append([]string{ids[0] + ":event", ids[0]}, want...)
		if got, err := s.Recent("one"); err != nil || !slices.Equal(got, want) {
			t.Fatal(got, err)
		}
	}
}

func TestCartridgeVersions(t *testing.T) {
	for _, tc := range []struct {
		rom  runner.Game
		size int
	}{
		{"roms/snes/Quartz Moon.sfc", 128 << 10}, {"roms/nes/Quartz Moon.nes", 128}, {"roms/nes/Quartz Moon.nes", 768},
	} {
		s, ids := versionFixture(t, tc.rom)
		s.ctx = t.Context()
		s.active = nil
		s.cores = t.TempDir()
		s.used = map[string]bool{}
		for _, auto := range []bool{false, true} {
			if id, err := s.Prepare(t.Context(), "one", "req", ids[0], auto); err != runner.ErrCore || id != "" || s.active != nil || len(s.used) != 0 {
				t.Fatal(tc.rom, id, err)
			}
		}
		for _, variant := range []string{"", "event"} {
			path := s.profile + "/" + tc.rom.SavePath(variant)
			writeBattery(t, path)
			data := make([]byte, tc.size)
			for _, changed := range []bool{false, true} {
				if changed {
					data[0] = 1
				}
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
				v, err := s.Versions("one", ids)
				if err != nil || len(v.Times) != 1 {
					t.Fatal(tc.rom, v, err)
				}
				times := v.Times[0]
				if times.Save.IsZero() == (changed || variant == "event") || times.Event.IsZero() == (changed && variant == "event") {
					t.Fatal(tc.rom, variant, times)
				}
			}
		}
		s.library = t.TempDir()
		if err := os.WriteFile(s.cores+"/"+tc.rom.CoreFile(), nil, 0600); err != nil {
			t.Fatal(err)
		}
		out, err := s.Event("one", events.Request{Verb: "events", Game: ids[0]})
		list, ok := out.(events.List)
		if err != nil || !ok || list.Events == nil || len(list.Events) != 0 || list.EventSave {
			t.Fatal(tc.rom, out, err)
		}
		if id, err := s.Prepare(t.Context(), "one", "req", ids[0], false, "event"); err != savefile.ErrMissing || id != "" {
			t.Fatal(tc.rom, id, err)
		}
	}
}
