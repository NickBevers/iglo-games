package library

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

type Console struct{ ID, Label string }

// Consoles are in the order of their first release. The TV shows them like this.
var Consoles = []Console{
	{"nes", "NES"},                 // 1983, as the Famicom
	{"fds", "Famicom Disk System"}, // 1986
	{"gb", "Game Boy"},             // 1989
	{"snes", "Super Nintendo"},     // 1990, as the Super Famicom
	{"n64", "Nintendo 64"},         // 1996
	{"gbc", "Game Boy Color"},      // 1998
	{"gba", "Game Boy Advance"},    // March 2001
	{"gc", "GameCube"},             // September 2001
	{"nds", "Nintendo DS"},         // 2004
	{"3ds", "Nintendo 3DS"},        // 2011
}

const maxSize = 8 << 20

type metadata struct {
	Group    string   `json:"g"`
	Title    string   `json:"t"`
	Category string   `json:"c"`
	Label    string   `json:"l"`
	Names    []string `json:"n"`
}
type Index map[string]struct {
	Files map[string]metadata `json:"files"`
}

func Load(path string) Index {
	if path == "" {
		return nil
	}
	idx, err := readIndex(path)
	if err != nil {
		log.Print("cannot load library index, using file names")
		return nil
	}
	return idx
}

var invalid = errors.New("invalid library index")

func readIndex(path string) (Index, error) {
	if !filepath.IsAbs(path) {
		return nil, invalid
	}
	info, err := os.Lstat(path)
	if err != nil || !safe(info) {
		return nil, invalid
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !safe(current) || !os.SameFile(info, current) {
		return nil, invalid
	}
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil || len(data) > maxSize || !utf8.Valid(data) {
		return nil, invalid
	}
	return parseIndex(data)
}

func safe(info os.FileInfo) bool {
	return info.Mode().IsRegular() && info.Mode().Perm()&0022 == 0 && info.Size() <= maxSize
}

func valid(s string, limit int) bool {
	// The JSON decoder replaces broken surrogate pairs with RuneError.
	return len(s) <= limit && strings.TrimSpace(s) != "" && !strings.ContainsRune(s, utf8.RuneError) && strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	}) < 0
}

// Decode would silently replace an earlier value with the same key.
func uniqueKeys(dec *json.Decoder, depth int) bool {
	const filesDepth = 3
	const aliasDepth = 6
	token, err := dec.Token()
	if err != nil || token == nil || depth > aliasDepth {
		return false
	}
	switch token {
	case json.Delim('{'):
		seen := map[string]bool{}
		for dec.More() {
			key, err := dec.Token()
			name, ok := key.(string)
			if err != nil || !ok || seen[name] || depth != filesDepth && name != strings.ToLower(name) {
				return false
			}
			seen[name] = true
			if !uniqueKeys(dec, depth+1) {
				return false
			}
		}
	case json.Delim('['):
		for dec.More() {
			if !uniqueKeys(dec, depth+1) {
				return false
			}
		}
	default:
		return true
	}
	_, err = dec.Token()
	return err == nil
}

func parseIndex(data []byte) (Index, error) {
	if !uniqueKeys(json.NewDecoder(bytes.NewReader(data)), 0) {
		return nil, invalid
	}
	var doc struct {
		Version int   `json:"version"`
		Systems Index `json:"systems"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&doc) != nil || dec.Decode(new(any)) != io.EOF || doc.Version != 1 || doc.Systems == nil {
		return nil, invalid
	}
	count, first := 0, ""
	for system, section := range doc.Systems {
		if !valid(system, 255) || strings.ContainsAny(system, `/\`) || system == "." || system == ".." || section.Files == nil {
			return nil, invalid
		}
		for name, m := range section.Files {
			if !valid(name, 255) || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
				return nil, invalid
			}
			if !valid(m.Group, 512) || !valid(m.Title, 512) || !valid(m.Label, 512) || !known(m.Category) {
				return nil, invalid
			}
			for _, n := range m.Names {
				if !valid(n, 512) {
					return nil, invalid
				}
			}
		}
		if !slices.ContainsFunc(Consoles, func(c Console) bool { return c.ID == system }) {
			if count == 0 || system < first {
				first = system
			}
			count++
			delete(doc.Systems, system)
		}
	}
	if count > 0 {
		log.Printf("Skipping unknown consoles in library index. Count %d, first %q", count, first)
	}
	return doc.Systems, nil
}
