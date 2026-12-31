// Package history keeps opaque IDs, save names and play times in the supervisor's
// private directory. Neither the catalog user nor the game can write here.
package history

import (
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/NickBevers/iglo-games/internal/fileflags"
)

const Limit = 20
const maxBytes = 8192

var unavailable = errors.New("game history unavailable")

var writers sync.Mutex

type saveName string

// A malformed save invalidates only its own entry.
func (s *saveName) UnmarshalJSON(data []byte) error {
	var value *string
	if json.Unmarshal(data, &value) != nil || value == nil {
		*s = "invalid"
	} else {
		*s = saveName(*value)
	}
	return nil
}

func ValidEntry(id, save string) bool {
	return ValidID(id) && (save == "" || save == "event")
}

func Key(id, save string) string {
	if save == "" {
		return id
	}
	return id + ":" + save
}

func ParseKey(key string) (id, save string, ok bool) {
	id, event := strings.CutSuffix(key, ":event")
	if event {
		save = "event"
	}
	return id, save, ValidID(id)
}

type play struct {
	ID     string   `json:"game_id"`
	Played int64    `json:"played_at"`
	Save   saveName `json:"save,omitempty"`
}

type state struct {
	Version int    `json:"version"`
	Games   []play `json:"games"`
}

// ValidID checks the catalog's unpadded URL encoding of a 32 byte digest.
func ValidID(id string) bool {
	if len(id) != 43 {
		return false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(id)
	return err == nil && len(b) == 32
}

func location(dir, device string) (string, error) {
	if !filepath.IsAbs(dir) || dir == "/" || dir != filepath.Clean(dir) || device == "" || len(device) > 128 {
		return "", unavailable
	}
	info, err := os.Lstat(dir)
	if err != nil || info.Mode() != os.ModeDir|0700 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return "", unavailable
	}
	key := sha256.Sum256([]byte(device))
	return filepath.Join(dir, hex.EncodeToString(key[:])+".json"), nil
}

func snapshot(path string, limit int64, choice bool) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|fileflags.NoAtime, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, unavailable
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Mode() != 0600 || info.Size() > limit || choice && info.Sys().(*syscall.Stat_t).Nlink > 1 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, unavailable
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, unavailable
	}
	return data, nil
}

func load(path string) ([]play, error) {
	data, err := snapshot(path, maxBytes, false)
	if err != nil || data == nil {
		return nil, err
	}
	var saved state
	if json.Unmarshal(data, &saved) != nil || saved.Version != 1 || saved.Games == nil {
		return nil, unavailable
	}
	// Preserve the most recent occurrence. Equal timestamps keep claim order.
	slices.SortStableFunc(saved.Games, func(a, b play) int { return cmp.Compare(b.Played, a.Played) })
	items := saved.Games[:0]
	seen := make(map[string]bool)
	for _, p := range saved.Games {
		key := Key(p.ID, string(p.Save))
		if p.Played <= 0 || !ValidEntry(p.ID, string(p.Save)) || seen[key] {
			continue
		}
		items = append(items, p)
		seen[key] = true
		if len(items) == Limit {
			break
		}
	}
	return items, nil
}

// Recent only reads the last complete snapshot. A new TV has no history.
func Recent(dir, device string) ([]string, error) {
	path, err := location(dir, device)
	if err != nil {
		return nil, err
	}
	items, err := load(path)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(items))
	for i, p := range items {
		ids[i] = Key(p.ID, string(p.Save))
	}
	return ids, nil
}

func Record(dir, device, id, save string) error {
	return recordAt(dir, device, id, save, time.Now().Unix())
}

func recordAt(dir, device, id, save string, played int64) error {
	if played <= 0 {
		return unavailable
	}
	return update(dir, device, play{id, played, saveName(save)})
}

func Remove(dir, device, id, save string) error {
	return update(dir, device, play{ID: id, Save: saveName(save)})
}

// A zero play time removes the entry. Readers see either complete snapshot.
func update(dir, device string, entry play) error {
	if !ValidEntry(entry.ID, string(entry.Save)) {
		return unavailable
	}
	writers.Lock()
	defer writers.Unlock()
	path, err := location(dir, device)
	if err != nil {
		return err
	}
	current, err := load(path)
	if err != nil {
		return err
	}
	if len(current) > 0 && entry == current[0] {
		return nil
	}
	games := slices.DeleteFunc(current, func(p play) bool { return p.ID == entry.ID && p.Save == entry.Save })
	if entry.Played != 0 {
		games = slices.Insert(games, 0, entry)
		games = games[:min(len(games), Limit)]
	} else if len(games) == len(current) {
		return nil
	}
	return publish(path, state{Version: 1, Games: games})
}

func publish(path string, value any) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".recent-")
	if err != nil {
		return unavailable
	}
	defer os.Remove(tmp.Name())
	writeErr := json.NewEncoder(tmp).Encode(value)
	if writeErr == nil {
		writeErr = tmp.Sync()
	}
	if tmp.Close() != nil || writeErr != nil || os.Rename(tmp.Name(), path) != nil {
		return unavailable
	}
	folder, err := os.Open(dir)
	if err != nil {
		return unavailable
	}
	defer folder.Close()
	if folder.Sync() != nil {
		return unavailable
	}
	return nil
}
