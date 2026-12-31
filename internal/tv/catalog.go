package tv

import (
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/NickBevers/iglo-games/internal/library"
	"github.com/NickBevers/iglo-games/internal/runner"
)

type system struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Count int    `json:"count"`
}
type game struct {
	ID                       string `json:"id"`
	System                   string `json:"system_id"`
	Title                    string `json:"title"`
	FullTitle                string `json:"full_title,omitempty"`
	HasCover                 bool   `json:"has_cover"`
	rom, cover, key, fullKey string
}
type Catalog struct {
	library *library.Library
	root    *os.Root
	systems []system
	games   []game
	byID    map[string]game
}

func opaque(s string) string {
	h := sha256.Sum256([]byte(s))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

var formats = []string{".png", ".jpg", ".jpeg", ".webp"}

func coverKey(stem string) string {
	return strings.ToLower(strings.Join(strings.Fields(stem), " "))
}

// Scan follows Iglo OS internal/agent/gaming.go at 08fe426f, checked 2026-12-21.
// Keep the read only root open for as long as the snapshot is served.
func Scan(root *os.Root) (*Catalog, error) {
	return ScanWithIndex(root, "")
}

func ScanWithIndex(root *os.Root, indexPath string) (*Catalog, error) {
	var roms []library.File
	c := &Catalog{root: root, systems: []system{}, byID: map[string]game{}}
	if info, err := root.Lstat("roms"); err != nil || !info.IsDir() {
		return nil, errors.New("missing roms directory")
	}
	for _, s := range []system{{"gb", "Game Boy", 0}, {"gbc", "Game Boy Color", 0}, {"gba", "Game Boy Advance", 0}, {"nds", "Nintendo DS", 0}, {"n64", "Nintendo 64", 0}, {"gc", "GameCube", 0}} {
		dir := "roms/" + s.ID
		entries, err := readDir(root, dir)
		if err != nil {
			return nil, err
		}
		art := "covers/" + s.ID
		images, err := readDir(root, art)
		if err != nil {
			return nil, err
		}
		files := map[string]string{}
		unique := map[string]string{}
		for _, e := range images {
			ext := path.Ext(e.Name())
			if !e.Type().IsRegular() || !slices.Contains(formats, strings.ToLower(ext)) {
				continue
			}
			stem := strings.TrimSuffix(e.Name(), ext)
			files[stem+strings.ToLower(ext)] = art + "/" + e.Name()
			key := coverKey(stem)
			if prev, ok := unique[key]; ok && prev != stem {
				unique[key] = ""
			} else {
				unique[key] = stem
			}
		}
		find := func(stem string) string {
			for _, ext := range formats {
				if f := files[stem+ext]; f != "" {
					return f
				}
			}
			return ""
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") || !utf8.ValidString(name) || strings.ContainsRune(name, '\\') || strings.IndexFunc(name, unicode.IsControl) >= 0 || (!e.Type().IsRegular() && !e.IsDir()) {
				continue
			}
			switch strings.ToLower(name) {
			case "gamelist.xml", "media", "images", "videos", "manuals":
				continue
			}
			if s.ID == "nds" && (!e.Type().IsRegular() || !runner.Game(dir+"/"+name).Supported()) {
				continue
			}
			stem := name
			if !e.IsDir() {
				stem = strings.TrimSuffix(name, path.Ext(name))
			}
			// A blank or control character title makes the TV reject the whole page.
			title := strings.TrimSpace(stem)
			if title == "" {
				continue
			}
			fullTitle := title
			if i := strings.IndexAny(title, "(["); i > 0 && strings.TrimSpace(title[:i]) != "" {
				title = strings.TrimSpace(title[:i])
			}
			g := game{ID: opaque(s.ID + "/" + name), System: s.ID, Title: title, key: strings.ToLower(title)}
			if fullTitle != title {
				g.FullTitle, g.fullKey = fullTitle, strings.ToLower(fullTitle)
			}
			if e.Type().IsRegular() {
				g.rom = dir + "/" + name
				roms = append(roms, library.File{System: s.ID, Name: name, ID: g.ID})
			}
			g.cover = find(stem)
			if fallback := unique[coverKey(stem)]; g.cover == "" && fallback != "" {
				g.cover = find(fallback)
			}
			g.HasCover = g.cover != ""
			c.games = append(c.games, g)
			c.byID[g.ID] = g
			s.Count++
			if s.Count == 5000 {
				break
			}
		}
		if s.Count > 0 {
			c.systems = append(c.systems, s)
		}
	}
	slices.SortFunc(c.games, func(a, b game) int {
		return cmp.Or(cmp.Compare(a.key, b.key), cmp.Compare(a.System, b.System), cmp.Compare(a.ID, b.ID))
	})
	c.library = library.Build(roms, library.Load(indexPath))
	return c, nil
}

func readDir(root *os.Root, dir string) ([]fs.DirEntry, error) {
	for _, p := range []string{path.Dir(dir), dir} {
		info, err := root.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New("invalid library directory")
		}
	}
	return fs.ReadDir(root.FS(), dir)
}

type page struct {
	Games []game `json:"games"`
	Next  string `json:"next_cursor"`
}

const pageSize = 48

func (c *Catalog) search(system, q, cursor string) (page, bool) {
	p := page{Games: []game{}}
	q = strings.ToLower(strings.TrimSpace(q))
	token := func(id string) string { return opaque(system + "\x00" + q + "\x00" + id) }
	for _, g := range c.games {
		if (system != "" && g.System != system) || (!strings.Contains(g.key, q) && !strings.Contains(g.fullKey, q)) {
			continue
		}
		if cursor != "" {
			if token(g.ID) == cursor {
				cursor = ""
			}
			continue
		}
		if len(p.Games) == pageSize {
			p.Next = token(p.Games[pageSize-1].ID)
			break
		}
		p.Games = append(p.Games, g)
	}
	return p, cursor == ""
}
