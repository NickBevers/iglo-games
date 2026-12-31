package library

import (
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

type File struct{ System, Name, ID string }
type Version struct{ ID, Label string }
type Game struct {
	System, Title, Category string
	Versions                []Version
	search, sortKey         string
}
type Library struct {
	Games      []*Game
	ByFile     map[string]*Game
	Categories map[string][]Category
	Digest     string
}

type groupKey struct {
	system, key       string
	separate, indexed bool
}

func Build(files []File, index Index) *Library {
	lib := &Library{ByFile: map[string]*Game{}, Categories: map[string][]Category{}}
	parsed := make([]candidate, 0, len(files))
	matches := map[groupKey]string{}
	digest := sha256.New()
	enc := json.NewEncoder(digest)
	for _, file := range files {
		m := index[file.System].Files[file.Name]
		enc.Encode(file)
		enc.Encode(m)
		v := parse(file, m)
		parsed = append(parsed, v)
		if m.Group != "" {
			key := groupKey{system: file.System, key: v.key, separate: v.separate}
			// An ambiguous title must not undo a split in the index.
			if old, ok := matches[key]; ok && old != m.Group {
				matches[key] = ""
			} else {
				matches[key] = m.Group
			}
		}
	}
	groups := map[groupKey][]candidate{}
	for _, v := range parsed {
		k := groupKey{system: v.System, key: v.key, separate: v.separate}
		group := v.Group
		if group == "" {
			group = matches[k]
		}
		if group != "" {
			k = groupKey{system: v.System, key: group, indexed: true}
		}
		groups[k] = append(groups[k], v)
	}
	bySystem := map[string][]*Game{}
	for _, members := range groups {
		slices.SortFunc(members, compare)
		g := makeGame(members)
		for _, v := range members {
			lib.ByFile[v.ID] = g
		}
		lib.Games = append(lib.Games, g)
		bySystem[g.System] = append(bySystem[g.System], g)
	}
	for system, games := range bySystem {
		lib.Categories[system] = categories(games)
	}
	slices.SortFunc(lib.Games, func(a, b *Game) int {
		return cmp.Or(cmp.Compare(a.sortKey, b.sortKey), cmp.Compare(a.System, b.System), cmp.Compare(a.Versions[0].ID, b.Versions[0].ID))
	})
	for _, g := range lib.Games {
		enc.Encode(g)
	}
	lib.Digest = base64.RawURLEncoding.EncodeToString(digest.Sum(nil))
	return lib
}

func makeGame(members []candidate) *Game {
	first := members[0]
	g := &Game{System: first.System, Title: first.Title, Category: "other"}
	var names []string
	editions := map[string]bool{}
	labels := map[string]int{}
	twins := map[string]int{}
	for _, v := range members {
		twins[v.Label]++
	}
	japan := true
	indexed := false
	newRetail := false
	for _, v := range members {
		if !indexed && v.Group != "" {
			g.Title = v.Title
			g.Category = v.Category
			indexed = true
		}
		if !v.extra && !v.japan {
			if v.Group == "" {
				newRetail = true
			}
			japan = false
		}
		names = append(names, v.stem(), v.Title)
		names = append(names, v.Names...)
		if editions[v.edition] {
			continue
		}
		editions[v.edition] = true
		label := v.Label
		if twins[label] > 1 && v.languages != "" {
			label += ", " + v.languages
		}
		labels[label]++
		if n := labels[label]; n > 1 {
			label += ", copy " + strconv.Itoa(n)
		}
		g.Versions = append(g.Versions, Version{v.ID, label})
	}
	switch {
	case first.extra:
		g.Category = "extras"
	case !indexed && japan:
		g.Category = "japan"
	case g.Category == "extras" || g.Category == "japan" && newRetail:
		g.Category = "other"
	}
	g.sortKey = strings.ToLower(g.Title)
	g.search = strings.ToLower(strings.Join(names, "\x00"))
	return g
}

func (g *Game) Matches(system, category, q string) bool {
	if system != "" && system != g.System {
		return false
	}
	switch category {
	case "":
		if q == "" && g.Category == "extras" {
			return false
		}
	case "all":
		if g.Category == "extras" {
			return false
		}
	default:
		if g.Category != category {
			return false
		}
	}
	return strings.Contains(g.search, q)
}
