package trialhost

import (
	"strings"
	"testing"

	"github.com/NickBevers/iglo-games/internal/runner"
)

func TestReleaseTarget(t *testing.T) {
	id := strings.Repeat("a", 64)
	for game, expect := range map[runner.Game][2]string{
		"roms/gba/Example (USA).gba":      {"retroarch", "/library/roms/gba/Example (USA).gba"},
		"roms/gc/Example $(anything).rvz": {"dolphin-emu", "--exec=/library/roms/gc/Example $(anything).rvz"},
	} {
		args := stopArgs(id, game)
		if len(args) != 11 || args[3] != "1000:1000" || args[4] != id || args[7] != orderlyStop || args[9] != expect[0] || args[10] != expect[1] || strings.Contains(args[7], string(game)) {
			t.Fatal("wrong release argument")
		}
	}
	if stopArgs("alias", "roms/gba/a.gba") != nil || stopArgs(id, "roms/gba/../a.gba") != nil || stopArgs(id, "roms/gc/a.gba") != nil {
		t.Fatal("unverified release target")
	}
}
