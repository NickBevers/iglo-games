package trialhost

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/NickBevers/iglo-games/internal/events"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/savefile"
	"github.com/NickBevers/iglo-games/internal/trial"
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

func TestFDSVersions(t *testing.T) {
	const rom runner.Game = "roms/fds/Cloud Reed.fds"
	s, ids := versionFixture(t, rom)
	s.library, s.cores, s.ctx, s.active = t.TempDir(), t.TempDir(), t.Context(), nil
	disk := make([]byte, 2*65500)
	copy(disk, "reed")
	header := make([]byte, 16)
	copy(header, "FDS\x1a\x02")
	file := s.library + "/" + string(rom)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(header, disk...), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.cores+"/"+runner.FCEUmmCore, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if id, err := s.Prepare(t.Context(), "one", "req", ids[0], true); err != runner.ErrBIOS || id != "" || s.active != nil || len(s.used) != 0 {
		t.Fatal(id, err)
	}
	if id, err := s.Prepare(t.Context(), "one", "req", ids[0], false, "event"); err != savefile.ErrMissing || id != "" {
		t.Fatal(id, err)
	}
	out, err := s.Event("one", events.Request{Verb: "events", Game: ids[0]})
	if err != nil || len(out.(events.List).Events) != 0 || out.(events.List).EventSave {
		t.Fatal(out, err)
	}
	save := s.profile + "/" + rom.SavePath("")
	writeBattery(t, s.profile+"/event-saves/fds/FCEUmm/Cloud Reed.srm")
	for i, want := range []bool{false, false, true, false} {
		if i > 0 {
			if i > 1 {
				disk[len(disk)-1] ^= 1
			}
			if err := os.MkdirAll(filepath.Dir(save), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(save, disk, 0600); err != nil {
				t.Fatal(err)
			}
		}
		v, err := s.Versions("one", ids)
		if err != nil || len(v.Times) != 1 || v.Times[0].Save.IsZero() == want || !v.Times[0].Event.IsZero() {
			t.Fatal(i, v, err)
		}
	}
}

func TestFDSMount(t *testing.T) {
	r := trial.Run{Library: "/data/games"}
	const cfg = `mounts = ["/data/games/roms:/library/roms:ro"]`
	got, err := mountFDS(cfg, &r)
	if err != nil || got != `mounts = ["/data/games/roms:/library/roms:ro", "/data/games/bios/fds:/library/bios/fds:ro"]` || len(r.Runtime) != 1 || r.Runtime[0] != (trial.Bind{Source: "/data/games/bios/fds", Destination: "/library/bios/fds"}) {
		t.Fatal(got, r.Runtime, err)
	}
	r.Runtime[0].Writable = true
	if _, err := mountFDS(cfg, &r); err == nil {
		t.Fatal("writable BIOS")
	}
}

// A setting that cannot take the BIOS refuses one game. It must not get as far
// as a session, because a failure there stops every console.
func TestFDSMountIsCheckedFirst(t *testing.T) {
	seed := t.TempDir()
	if canMountFDS(seed, "/data/games") {
		t.Fatal("no settings")
	}
	if err := os.MkdirAll(seed+"/state/cfg", 0700); err != nil {
		t.Fatal(err)
	}
	for cfg, want := range map[string]bool{
		`mounts = ['/data/games/roms:/library/roms:ro']`:        true,
		`mounts = ["/data/games/roms:/library/roms:ro"]`:        true,
		`mounts = ["/data/games/roms:/library/roms:ro,rslave"]`: false,
		`mounts = ["/data/games/roms:/library/roms"]`:           false,
		`mounts = ["/other/roms:/library/roms:ro"]`:             false,
	} {
		if err := os.WriteFile(seed+"/state/cfg/config.toml", []byte(cfg), 0600); err != nil {
			t.Fatal(err)
		}
		if got := canMountFDS(seed, "/data/games"); got != want {
			t.Error(cfg, got)
		}
	}
}

func TestAzaharPreparation(t *testing.T) {
	const rom runner.Game = "roms/3ds/Stone Rain.3ds"
	s, ids := versionFixture(t, rom)
	s.ctx, s.active, s.cores, s.used = t.Context(), nil, t.TempDir(), map[string]bool{}
	id := ids[0]
	if _, err := s.Prepare(t.Context(), "one", "req", id, true); err != runner.ErrCore {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.cores+"/"+runner.AzaharCore, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prepare(t.Context(), "one", "req", id, true, "00000000000000000000000-AAAAAAAAAAAAAAAAAAAAAAAAAA"); err != trial.ErrUnavailable {
		t.Fatal(err)
	}
	if _, err := s.Prepare(t.Context(), "one", "req", id, false, "event"); err != savefile.ErrMissing {
		t.Fatal(err)
	}
	if _, err := s.Checkpoints("one", id); err != trial.ErrUnavailable || s.active != nil || len(s.used) != 0 {
		t.Fatal(err)
	}
	out, err := s.Event("one", events.Request{Verb: "backups", Game: id})
	if backups, ok := out.(events.Backups); err != nil || !ok || len(backups.Backups) != 0 {
		t.Fatal(out, err)
	}
	done := make(chan struct{})
	s.provision = func(_ context.Context, game runner.Game, auto bool) (generation, error) {
		if auto || game != rom {
			t.Error(game, auto)
		}
		return generation{new(fakeLease), func(context.Context) error { <-done; return nil }}, nil
	}
	launch, err := s.Prepare(t.Context(), "one", "req", id, true)
	if err != nil || launch != "id" {
		t.Fatal(launch, err)
	}
	if _, err := s.Pause(t.Context(), "one", launch, true); err != trial.ErrUnavailable {
		t.Fatal(err)
	}
	close(done)
	if err := s.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestUntrustedOptionalCore(t *testing.T) {
	for _, rom := range []runner.Game{"roms/3ds/A.3ds", "roms/nds/A.nds", "roms/snes/A.sfc", "roms/nes/A.nes", "roms/fds/A.fds"} {
		s, ids := versionFixture(t, rom)
		s.ctx, s.active, s.cores, s.used = t.Context(), nil, t.TempDir(), map[string]bool{}
		s.provision = func(context.Context, runner.Game, bool) (generation, error) {
			return generation{}, runner.ErrHost
		}
		path := s.cores + "/" + rom.CoreFile()
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0666); err != nil {
			t.Fatal(err)
		}
		_, err := s.Prepare(t.Context(), "one", "req", ids[0], false)
		if s.Wait() != nil || err != runner.ErrCore || len(s.used) != 0 {
			t.Error(rom, err)
		}
	}
}
