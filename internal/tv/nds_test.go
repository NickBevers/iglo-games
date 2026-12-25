package tv

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCatalogListsOnlyDSCartridgeFiles(t *testing.T) {
	dir := t.TempDir()
	nds := filepath.Join(dir, "roms", "nds")
	if err := os.MkdirAll(filepath.Join(nds, "Directory.nds"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Platinum (USA) (Rev 1).nds", "Platinum (Beta r13858).nds", "Platinum.ids", "Save.srm", "Unconfigured.dsi"} {
		if err := os.WriteFile(filepath.Join(nds, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	catalog, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.systems) != 1 || catalog.systems[0].ID != "nds" || catalog.systems[0].Count != 3 || len(catalog.games) != 3 {
		t.Fatalf("unexpected Nintendo DS catalog: %+v", catalog.systems)
	}
	page, ok := catalog.search("nds", "rev 1", "")
	if !ok || len(page.Games) != 1 || page.Games[0].FullTitle != "Platinum (USA) (Rev 1)" {
		t.Fatalf("retail revision search is ambiguous: %+v", page)
	}
	page, ok = catalog.search("nds", "beta r13858", "")
	if !ok || len(page.Games) != 1 || page.Games[0].FullTitle != "Platinum (Beta r13858)" {
		t.Fatalf("beta revision label is missing: %+v", page)
	}
}
