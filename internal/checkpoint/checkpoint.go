// Package checkpoint keeps named and automatic emulator states per game. The
// game container writes the profile, so the host treats every file as hostile.
package checkpoint

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/NickBevers/iglo-games/internal/fileflags"
)

type Kind string

const (
	Auto   Kind = "auto"
	Undo   Kind = "undo"
	Manual Kind = "manual"
)

type Entry struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Kind    Kind      `json:"kind"`
	Created time.Time `json:"created_at"`
	Core    string    `json:"core"`
}

var (
	ErrSpace   = errors.New("disk_full")
	ErrMissing = errors.New("checkpoint_missing")
	ErrCore    = errors.New("core_mismatch")
	ErrLimit   = errors.New("checkpoint_limit")
	ErrName    = errors.New("invalid_name")
	ErrInvalid = errors.New("checkpoint_invalid")
	validID    = regexp.MustCompile("^[0-9]{23}-[A-Z2-7]{26}$")
	validCore  = regexp.MustCompile("^[0-9a-f]{64}$")
)

func GameID(rom string) (string, error) {
	if !fs.ValidPath(rom) || !strings.HasPrefix(rom, "roms/") || strings.Count(rom, "/") != 2 || strings.ContainsRune(rom, 0) {
		return "", ErrInvalid
	}
	hash := sha256.Sum256([]byte(rom[5:]))
	return base64.RawURLEncoding.EncodeToString(hash[:]), nil
}

func SaveID(rom, save string) (string, error) {
	if strings.HasPrefix(rom, "roms/3ds/") {
		return "", ErrInvalid
	}
	switch save {
	case "":
		return GameID(rom)
	case "event":
		if strings.HasPrefix(rom, "roms/fds/") {
			return "", ErrInvalid
		}
		return GameID(rom + "#event")
	default:
		return "", ErrInvalid
	}
}

func validGame(game string) bool {
	if len(game) != 43 {
		return false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(game)
	return err == nil && len(b) == 32
}

func clean(name string) (string, error) {
	if !utf8.ValidString(name) {
		return "", ErrName
	}
	for _, r := range name {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return "", ErrName
		}
	}
	name = strings.TrimSpace(name)
	if len(name) > 120 || utf8.RuneCountInString(name) > 40 {
		return "", ErrName
	}
	return name, nil
}

type Store struct {
	root    *os.Root
	profile string
	Reserve uint64
}

func Open(profile string) (*Store, error) {
	profile = path.Clean(profile)
	p, err := os.OpenRoot(path.Dir(profile))
	if err != nil {
		return nil, err
	}
	defer p.Close()
	root, err := child(p, path.Base(profile), false)
	if err != nil {
		return nil, err
	}
	return &Store{root, profile, 2 << 30}, nil
}

func (s *Store) Close() error { return s.root.Close() }

func (s *Store) game(game string, create bool) (*os.Root, error) {
	if !validGame(game) {
		return nil, ErrInvalid
	}
	dir, err := directory(s.root, "checkpoints/"+game, create)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrMissing
	}
	return dir, err
}

// Struct decoding alone accepts duplicate keys, alternate casing and null.
func decode(data []byte) (Entry, error) {
	var e Entry
	fields := map[string]any{"id": &e.ID, "name": &e.Name, "kind": &e.Kind, "created_at": &e.Created, "core": &e.Core}
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return Entry{}, ErrInvalid
	}
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] == nil {
			return Entry{}, ErrInvalid
		}
		var value json.RawMessage
		if dec.Decode(&value) != nil || len(value) == 0 || value[0] != '"' || json.Unmarshal(value, fields[name]) != nil {
			return Entry{}, ErrInvalid
		}
		delete(fields, name)
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') || len(fields) != 0 || dec.Decode(new(any)) != io.EOF {
		return Entry{}, ErrInvalid
	}
	return e, nil
}

func read(dir *os.Root, id string) (Entry, error) {
	return readEntry(dir, id, nil)
}

func readEntry(dir *os.Root, id string, uid *uint32) (Entry, error) {
	flags := 0
	if uid != nil {
		flags = fileflags.NoAtime
	}
	f, info, err := checkedOpen(dir, id+".json", false, flags)
	if errors.Is(err, os.ErrNotExist) {
		return Entry{}, ErrMissing
	}
	if err != nil {
		return Entry{}, err
	}
	defer f.Close()
	const limit = 4096
	if info.Size() > limit || uid != nil && !owned(info, *uid, false) {
		return Entry{}, ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit || !utf8.Valid(data) {
		return Entry{}, ErrInvalid
	}
	e, err := decode(data)
	if err != nil || e.ID != id || e.Created.IsZero() ||
		!validCore.MatchString(e.Core) || e.Kind != Auto && e.Kind != Manual && e.Kind != Undo {
		return Entry{}, ErrInvalid
	}
	if name, err := clean(e.Name); err != nil || name != e.Name {
		return Entry{}, ErrInvalid
	}
	state, err := dir.Lstat(id + ".state")
	if errors.Is(err, os.ErrNotExist) {
		return Entry{}, ErrMissing
	}
	if err != nil || !state.Mode().IsRegular() || state.Size() < 0 || state.Size() > maxState || uid != nil && (!owned(state, *uid, false) || state.Size() == 0) {
		return Entry{}, ErrInvalid
	}
	return e, nil
}

const maxNames = 4096

func scan(dir *os.Root) ([]Entry, []string, error) {
	return scanEntries(dir, nil)
}

func scanEntries(dir *os.Root, uid *uint32) ([]Entry, []string, error) {
	flags := 0
	if uid != nil {
		flags = fileflags.NoAtime
	}
	folder, err := dir.OpenFile(".", flags, 0)
	if err != nil {
		return nil, nil, err
	}
	defer folder.Close()
	names, err := folder.Readdirnames(maxNames + 1)
	if err != nil && err != io.EOF {
		return nil, nil, err
	}
	if len(names) > maxNames {
		return nil, nil, ErrLimit
	}
	var entries []Entry
	for _, name := range names {
		id, ok := strings.CutSuffix(name, ".json")
		if !ok || !validID.MatchString(id) {
			if uid != nil && !validCompanion(dir, name, *uid) {
				return nil, nil, ErrInvalid
			}
			continue
		}
		e, err := readEntry(dir, id, uid)
		if err == nil {
			entries = append(entries, e)
		} else if !errors.Is(err, ErrMissing) && (uid != nil || !errors.Is(err, ErrInvalid)) {
			return nil, nil, err
		}
	}
	slices.SortFunc(entries, func(a, b Entry) int {
		if c := b.Created.Compare(a.Created); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	return entries, names, nil
}

func (s *Store) List(game string) ([]Entry, error) {
	dir, err := s.game(game, false)
	if err == ErrMissing {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	entries, _, err := scan(dir)
	return entries, err
}

func (s *Store) lookup(game, id, core string) (*os.Root, Entry, error) {
	if !validID.MatchString(id) || !validCore.MatchString(core) {
		return nil, Entry{}, ErrInvalid
	}
	dir, err := s.game(game, false)
	if err != nil {
		return nil, Entry{}, err
	}
	e, err := read(dir, id)
	if err == nil && e.Core != core {
		err = ErrCore
	}
	if err != nil {
		dir.Close()
		return nil, Entry{}, err
	}
	return dir, e, nil
}

func (s *Store) Get(game, id, core string) (Entry, error) {
	dir, e, err := s.lookup(game, id, core)
	if err == nil {
		dir.Close()
	}
	return e, err
}

func (s *Store) CopyState(game, id, core, destination string) error {
	dir, _, err := s.lookup(game, id, core)
	if err != nil {
		return err
	}
	defer dir.Close()
	f, info, err := checked(dir, id+".state", false)
	if errors.Is(err, os.ErrNotExist) {
		return ErrMissing
	}
	if err != nil {
		return err
	}
	defer f.Close()
	if strings.HasPrefix(destination, "checkpoints/") || strings.HasSuffix(destination, ".srm") {
		return ErrInvalid
	}
	p, err := parent(s.root, destination)
	if err != nil {
		return err
	}
	defer p.Close()
	name := path.Base(destination)
	old, err := p.Lstat(name)
	if err == nil && !old.Mode().IsRegular() {
		return ErrInvalid
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := s.checkCopy(game, info.Size()); err != nil {
		return err
	}
	if err := publish(p, name, f, info.Size()); err != nil {
		return err
	}
	return syncDir(p)
}

func (s *Store) Add(game, source string, kind Kind, name, core string, now time.Time) (Entry, error) {
	now = now.UTC()
	if !validCore.MatchString(core) || kind != Manual && kind != Auto && kind != Undo || now.IsZero() || now.Year() < 0 || now.Year() > 9999 {
		return Entry{}, ErrInvalid
	}
	name, err := clean(name)
	if err != nil {
		return Entry{}, err
	}
	dir, err := s.game(game, true)
	if err != nil {
		return Entry{}, err
	}
	defer dir.Close()
	folder, err := dir.Open(".")
	if err != nil {
		return Entry{}, err
	}
	defer folder.Close()
	if err := lock(folder); err != nil {
		return Entry{}, err
	}
	entries, names, err := scan(dir)
	if err != nil {
		return Entry{}, err
	}
	if len(names) > maxNames-2 {
		return Entry{}, ErrLimit
	}
	if kind == Manual {
		count := 0
		for _, e := range entries {
			if e.Kind == Manual {
				count++
			}
		}
		if count >= 50 {
			return Entry{}, ErrLimit
		}
	}
	id := strings.ReplaceAll(now.Format("20060102150405.000000000"), ".", "") + "-" + rand.Text()
	e := Entry{id, name, kind, now, core}
	data, err := json.Marshal(e)
	if err != nil {
		return Entry{}, err
	}
	if err := s.save(dir, game, source, id+".state"); err != nil {
		return Entry{}, err
	}
	if err := publish(dir, id+".json", bytes.NewReader(data), int64(len(data))); err != nil {
		return Entry{}, err
	}
	if err := folder.Sync(); err != nil {
		return Entry{}, err
	}
	if kind == Undo {
		count := 1
		for _, old := range entries {
			if old.Kind != Undo {
				continue
			}
			count++
			if count > 10 {
				if err := remove(dir, old.ID); err != nil {
					return e, err
				}
			}
		}
		return e, folder.Sync()
	}
	if kind == Auto {
		if err := prune(dir, entries, names, now); err != nil {
			return e, err
		}
		return e, folder.Sync()
	}
	return e, nil
}

func (s *Store) Delete(game, id string) error {
	if !validID.MatchString(id) {
		return ErrInvalid
	}
	dir, err := s.game(game, false)
	if err != nil {
		return err
	}
	defer dir.Close()
	folder, err := dir.Open(".")
	if err != nil {
		return err
	}
	defer folder.Close()
	if err := lock(folder); err != nil {
		return err
	}
	if _, err := read(dir, id); err != nil {
		return err
	}
	if err := remove(dir, id); err != nil {
		return err
	}
	return folder.Sync()
}

func remove(dir *os.Root, id string) error {
	for _, suffix := range []string{".json", ".state"} {
		if err := dir.Remove(id + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func prune(dir *os.Root, entries []Entry, names []string, now time.Time) error {
	// The new checkpoint already owns one slot and its hour.
	hours := map[time.Time]bool{now.Truncate(time.Hour): true}
	count := 1
	for _, e := range entries {
		if e.Kind != Auto {
			continue
		}
		// Wait for the clock to catch up before evicting future saves.
		if e.Created.After(now) {
			continue
		}
		count++
		hour := e.Created.UTC().Truncate(time.Hour)
		if count <= 10 || !hours[hour] && e.Created.After(now.Add(-24*time.Hour)) {
			hours[hour] = true
			continue
		}
		if err := remove(dir, e.ID); err != nil {
			return err
		}
	}
	for _, name := range names {
		if id, ok := strings.CutSuffix(name, ".state"); ok && validID.MatchString(id) {
			if _, err := dir.Lstat(id + ".json"); !errors.Is(err, os.ErrNotExist) {
				continue
			}
		} else if !strings.HasPrefix(name, ".tmp-") {
			continue
		}
		info, err := dir.Lstat(name)
		if err == nil && info.Mode().IsRegular() && info.ModTime().Before(now.Add(-time.Hour)) {
			if err := dir.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}
