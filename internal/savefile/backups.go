package savefile

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

const Limit = 50
const damagedLimit = 5
const maxJSON = 1024

var damagedName = regexp.MustCompile(`^damaged-[A-Z2-7]{26}\.srm$`)
var identifier = regexp.MustCompile("^[A-Za-z0-9-]{1,64}$")
var digest = regexp.MustCompile("^[0-9a-f]{64}$")

type Backup struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created_at"`
	Reason  string    `json:"reason"`
}

type metadata struct {
	Backup
	SHA   string `json:"sha256"`
	Event string `json:"event_id"`
}

func meta(d *os.Root, id string) (metadata, error) {
	var m metadata
	if !identifier.MatchString(id) {
		return m, ErrBackup
	}
	snap, err := readFile(d, id+".json", maxJSON, false)
	if err != nil || json.Unmarshal(snap.Data, &m) != nil || m.ID != id || m.Created.IsZero() || m.Reason != "event" && m.Reason != "restore" || !identifier.MatchString(m.Event) || !digest.MatchString(m.SHA) {
		return m, ErrBackup
	}
	return m, nil
}

func (s Store) Backups() ([]Backup, error) {
	out := []Backup{}
	d, err := s.dir("save-backups", s.Game, nil)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer d.Close()
	files, err := names(d)
	if err != nil {
		return nil, err
	}
	for _, name := range files {
		id, ok := strings.CutSuffix(name, ".json")
		if !ok {
			continue
		}
		m, e := meta(d, id)
		if e != nil {
			continue
		}
		saved, e := read(d, id+".srm", s.Size)
		if e != nil || saved.Digest() != m.SHA {
			continue
		}
		out = append(out, m.Backup)
		if len(out) == Limit {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out, nil
}

// Count battery files even when their metadata is missing or damaged.
func capacity(d *os.Root) error {
	files, err := names(d)
	if err != nil {
		return err
	}
	n := 0
	for _, name := range files {
		if strings.HasSuffix(name, ".srm") && !damagedName.MatchString(name) {
			n++
			if n >= Limit {
				return ErrLimit
			}
		}
	}
	return nil
}

func (s Store) stage(d *os.Root, kind, name string, data []byte, owner os.FileInfo) error {
	tmp := ".iglo-" + kind + "-" + rand.Text()
	if _, err := s.write(d, tmp, data, owner); err != nil {
		return err
	}
	if err := s.step(kind + " rename"); err != nil {
		return err
	}
	return d.Rename(tmp, name)
}

func (s Store) commitBackup(d *os.Root) error {
	if err := s.step("backup sync"); err != nil {
		return err
	}
	sync := syncDir
	if s.syncBackup != nil {
		sync = s.syncBackup
	}
	if err := sync(d); err != nil {
		return err
	}
	return s.step("backup synced")
}

// Replace requires the admission guard. Keep every completed backup.
func (s Store) Replace(old Snapshot, data []byte, event, reason string) (string, error) {
	d, err := s.dir("save-backups", s.Game, old.info)
	if err != nil {
		return "", err
	}
	defer d.Close()
	if err = capacity(d); err != nil {
		return "", err
	}
	id := rand.Text()
	m := metadata{Backup{id, time.Now().UTC(), reason}, old.Digest(), event}
	raw, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	if err = s.stage(d, "backup", id+".srm", old.Data, old.info); err != nil {
		return "", err
	}
	if err = s.stage(d, "metadata", id+".json", raw, old.info); err != nil {
		return "", err
	}
	if err = s.commitBackup(d); err != nil {
		return "", err
	}
	saved, e := read(d, id+".srm", s.Size)
	verified, err := meta(d, id)
	if err != nil || e != nil || saved.Digest() != m.SHA || verified != m || !s.current(d, "save-backups", s.Game) {
		return "", ErrBackup
	}
	if err = s.swap(old, data, true); err != nil {
		return "", err
	}
	return id, nil
}

func (s Store) Restore(id string) error {
	d, err := s.dir("save-backups", s.Game, nil)
	if errors.Is(err, os.ErrNotExist) {
		return ErrBackup
	}
	if err != nil {
		return err
	}
	defer d.Close()
	m, err := meta(d, id)
	if err != nil {
		return err
	}
	selected, err := read(d, id+".srm", s.Size)
	if err != nil || selected.Digest() != m.SHA {
		return ErrBackup
	}
	old, err := s.Read(true)
	if errors.Is(err, ErrMissing) {
		return s.swap(Snapshot{info: selected.info}, selected.Data, true)
	}
	if errors.Is(err, ErrUnsupported) {
		// Keep a separate copy before the atomic replacement. A crash
		// must never leave a gap at the event path.
		old, err = s.snapshot(true, false)
		if err != nil {
			return err
		}
		if err = s.keepDamaged(d, old); err != nil {
			return err
		}
		return s.swap(old, selected.Data, true)
	}
	if err != nil {
		return err
	}
	_, err = s.Replace(old, selected.Data, m.Event, "restore")
	return err
}

func (s Store) keepDamaged(d *os.Root, old Snapshot) error {
	files, err := names(d)
	if err != nil {
		return err
	}
	var copies []os.FileInfo
	for _, name := range files {
		if !damagedName.MatchString(name) {
			continue
		}
		info, err := d.Lstat(name)
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() && info.Size() < int64(s.Size) {
			copies = append(copies, info)
		}
	}
	name := "damaged-" + rand.Text() + ".srm"
	duplicate := false
	if len(copies) >= damagedLimit {
		sort.Slice(copies, func(i, j int) bool { return copies[i].ModTime().Before(copies[j].ModTime()) })
		name = copies[0].Name()
		for _, info := range copies {
			saved, err := read(d, info.Name(), len(old.Data))
			if err == nil && saved.Digest() == old.Digest() {
				name, duplicate = info.Name(), true
				break
			}
		}
	}
	if !duplicate {
		if err := s.stage(d, "backup", name, old.Data, old.info); err != nil {
			return err
		}
	}
	// Older versions could leave more than five damaged copies.
	excess := len(copies) - damagedLimit
	for _, info := range copies {
		if excess <= 0 {
			break
		}
		if info.Name() == name {
			continue
		}
		if err := d.Remove(info.Name()); err != nil {
			return err
		}
		excess--
	}
	if err := s.commitBackup(d); err != nil {
		return err
	}
	saved, err := read(d, name, len(old.Data))
	if err != nil || saved.Digest() != old.Digest() || !s.current(d, "save-backups", s.Game) {
		return ErrBackup
	}
	return nil
}
