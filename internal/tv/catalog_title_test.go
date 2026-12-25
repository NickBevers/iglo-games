package tv

import (
	"os"
	"testing"
)

func TestMalformedNamesCannotInvalidateTVPage(t *testing.T) {
	_, c, dir := fixture(t)
	for _, name := range []string{"Bad\tTitle.gba", "Bad\u0085Title.gba", "   .gba", "  Good (USA).gba"} {
		if err := os.WriteFile(dir+"/roms/gba/"+name, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	next, err := Scan(c.root)
	if err != nil {
		t.Fatal(err)
	}
	page, ok := next.search("gba", "", "")
	if !ok || len(page.Games) != 2 || page.Games[0].Title != "Good" || page.Games[1].Title != "Pokémon" {
		t.Fatal("invalid game page", page.Games)
	}
	if game, err := next.Selection(page.Games[0].ID); err != nil || game != "roms/gba/  Good (USA).gba" {
		t.Fatal("display title changed game identity")
	}
}
