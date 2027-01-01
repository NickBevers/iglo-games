package trial_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/emeraldgift"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/trial"
	"github.com/NickBevers/iglo-games/internal/trialhost"
)

func TestSupervisorEventClaim(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir, err := os.MkdirTemp("/tmp", "claim-")
	must(err)
	defer os.RemoveAll(dir)
	uid := uint32(os.Getuid())
	if uid == 0 {
		uid = 1000
	}
	const rom runner.Game = "roms/gba/Test.gba"
	r := trial.Run{ClientID: 42, UID: uid, Library: dir, RunDir: dir + "/" + strings.Repeat("a", 32), Profile: dir + "/profile", ImageID: "sha256:" + strings.Repeat("1", 64)}
	must(os.Mkdir(r.RunDir, 0700))
	must(os.MkdirAll(dir+"/roms/gba", 0700))
	must(os.WriteFile(dir+"/"+string(rom), append(make([]byte, 0xac), "BPEE"...), 0600))
	must(os.MkdirAll(r.Profile+"/event-saves/mGBA", 0700))
	must(os.WriteFile(r.Profile+"/event-saves/mGBA/Test.srm", make([]byte, emeraldgift.SaveSize), 0600))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	// An interrupted first publication left its staging link and edit marker.
	must(os.WriteFile(r.Profile+".edit", nil, 0600))
	must(os.Link(r.Profile+".edit", r.Profile+".admission"))
	must(os.Link(r.Profile+"/event-saves/mGBA/Test.srm", r.Profile+"/event-saves/mGBA/.iglo-gift-"+strings.Repeat("A", 26)))
	s, err := trialhost.NewSupervisor(ctx, "tv", r, func(string) (runner.Game, error) { return rom, nil },
		func(context.Context, runner.Game, bool) (*trial.Lease, func(context.Context) error, error) {
			l, err := trial.NewLease("tv", r)
			if err != nil {
				return nil, nil, err
			}
			return l, l.HandoffForTest, nil
		})
	must(err)
	_, err = s.Prepare(ctx, "tv", "request", "game", false, "event")
	must(err)
	var save string
	got, _, _, err := trial.ReceiveSession(ctx, r.RunDir+"/claim/launch.sock", dir, &save)
	must(err)
	must(s.Wait())
	if got != rom || save != "event" {
		t.Fatalf("claim %q save=%q", got, save)
	}
}
