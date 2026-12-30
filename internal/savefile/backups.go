package savefile

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

const Limit = 50
const maxJSON = 1024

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
	f, err := d.Open(".")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	names, err := f.Readdirnames(2*Limit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(names) > 2*Limit {
		return nil, ErrLimit
	}
	for _, name := range names {
		id, ok := strings.CutSuffix(name, ".json")
		if !ok {
			continue
		}
		m, err := meta(d, id)
		if err != nil {
			return nil, err
		}
		out = append(out, m.Backup)
	}
	if len(out) > Limit {
		return nil, ErrLimit
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out, nil
}

// Replace requires the admission guard. Keep every completed backup.
func (s Store) Replace(old Snapshot, data []byte, event, reason string) (string, error) {
	list, err := s.Backups()
	if err != nil {
		return "", err
	}
	if len(list) >= Limit {
		return "", ErrLimit
	}
	d, err := s.dir("save-backups", s.Game, old.info)
	if err != nil {
		return "", err
	}
	defer d.Close()
	id := rand.Text()
	m := metadata{Backup{id, time.Now().UTC(), reason}, old.Digest(), event}
	raw, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	if _, err = s.write(d, id+".srm", old.Data, old.info); err != nil {
		return "", err
	}
	if _, err = s.write(d, id+".json", raw, old.info); err != nil {
		return "", err
	}
	if err = s.step("backup sync"); err != nil {
		return "", err
	}
	if err = syncDir(d); err != nil {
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
	if err != nil {
		return err
	}
	_, err = s.Replace(old, selected.Data, m.Event, "restore")
	return err
}
