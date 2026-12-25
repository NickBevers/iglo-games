package tv

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func fixturePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestCoverLimits(t *testing.T) {
	s, c, dir := fixture(t)
	g := c.games[1]
	for _, tc := range []struct {
		w, h, pad, status int
	}{
		{1024, 512, 2 << 20, 200},
		{4096, 2048, 0, 200},
		{8192, 4096, 0, 404},
		{1, 1, 10 << 20, 404},
	} {
		data := append(fixturePNG(t, tc.w, tc.h), make([]byte, tc.pad)...)
		if err := os.WriteFile(filepath.Join(dir, g.cover), data, 0600); err != nil {
			t.Fatal(err)
		}
		res := call(s, "GET", "/games/"+g.ID+"/cover", tv1, "")
		if res.Code != tc.status {
			t.Fatalf("%+v got %d", tc, res.Code)
		}
		if res.Code == 200 {
			if res.Body.Len() > 2<<20 {
				t.Fatal("cover too large")
			}
			out, err := png.Decode(res.Body)
			if err != nil || out.Bounds().Size() != image.Pt(640, 320) {
				t.Fatalf("invalid thumbnail for %+v: %v", tc, err)
			}
		}
	}
}

func TestLocalCoverMatch(t *testing.T) {
	_, c, dir := fixture(t)
	for _, name := range []string{"roms/gba/First Game.gba", "covers/gba/FIRST  game.jpg", "roms/gba/Second Game.gba", "covers/gba/Second  Game.png", "covers/gba/Second   Game.jpg", "covers/gba/Pokémon  (USA).jpg", "roms/gba/First Game (Europe).gba"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	next, err := Scan(c.root)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"First Game":          "covers/gba/FIRST  game.jpg",
		"Second Game":         "",
		"First Game (Europe)": "",
		"Pokémon (USA)":       "covers/gba/Pokémon (USA).PNG",
	} {
		if got := next.byID[opaque("gba/"+name+".gba")].cover; got != want {
			t.Errorf("%s matched %q, want %q", name, got, want)
		}
	}
}
