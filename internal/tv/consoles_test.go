package tv

import (
	"os"
	"strings"
	"testing"

	"github.com/NickBevers/iglo-games/internal/runner"
)

func TestCartridgeCatalog(t *testing.T) {
	for _, tc := range []struct{ system, ext, label, core string }{
		{"snes", ".SFC", "Super Nintendo", "snes9x_libretro.so"},
		{"fds", ".FDS", "Famicom Disk System", "fceumm_libretro.so"},
		{"nes", ".nes", "NES", "fceumm_libretro.so"},
	} {
		t.Run(tc.system, func(t *testing.T) {
			root := libraryRoot(t)
			dir := "roms/" + tc.system + "/"
			if err := root.MkdirAll(dir+"Folder"+tc.ext, 0700); err != nil {
				t.Fatal(err)
			}
			name := "Quartz Moon (Rev 2)" + tc.ext
			wrong := "Other.fds"
			if tc.system == "fds" {
				wrong = "Other.nes"
			}
			for _, f := range []string{name, "Bad#" + tc.ext, ".Hidden" + tc.ext, "Other.zip", "Other.7z", wrong, "Other.smc", "Other" + tc.ext + ".zip"} {
				if err := os.WriteFile(root.Name()+"/"+dir+f, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			c, err := Scan(root)
			if err != nil || len(c.systems) != 1 || c.systems[0] != (system{tc.system, tc.label, 1}) {
				t.Fatal(c, err)
			}
			id := c.games[0].ID
			g, err := c.Selection(id)
			if err != nil || string(g) != dir+name || g.CoreFile() != tc.core {
				t.Fatal(g, err)
			}
			s, err := NewBrokered(c, map[string]string{"one": tv1}, &fakeBroker{err: runner.ErrCore})
			if err != nil {
				t.Fatal(err)
			}
			w := call(s, "POST", "/launches", tv1, `{"game_id":"`+id+`","request_id":"r"}`)
			if w.Code != 422 || !strings.Contains(w.Body.String(), "core_missing") {
				t.Fatal(w.Code, w.Body)
			}
		})
	}
}
