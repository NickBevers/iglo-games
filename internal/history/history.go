// Package history keeps only opaque IDs and play times in the supervisor's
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
	"syscall"
	"time"
)

const Limit = 20
const maxBytes = 8192

var unavailable = errors.New("game history unavailable")

type play struct {
	ID     string `json:"game_id"`
	Played int64  `json:"played_at"`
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

func load(path string) ([]play, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, unavailable
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Mode() != 0600 || info.Size() > maxBytes || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, unavailable
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	var saved state
	if err != nil || len(data) > maxBytes || json.Unmarshal(data, &saved) != nil || saved.Version != 1 || saved.Games == nil {
		return nil, unavailable
	}
	// Preserve the most recent occurrence. Equal timestamps keep claim order.
	slices.SortStableFunc(saved.Games, func(a, b play) int { return cmp.Compare(b.Played, a.Played) })
	items := saved.Games[:0]
	seen := make(map[string]bool)
	for _, p := range saved.Games {
		if p.Played <= 0 || !ValidID(p.ID) || seen[p.ID] {
			continue
		}
		items = append(items, p)
		seen[p.ID] = true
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
		ids[i] = p.ID
	}
	return ids, nil
}

// Record runs once after a successful handoff. One supervisor owns the
// device and serializes game claims. Readers can use either complete file.
func Record(dir, device, id string) error {
	return recordAt(dir, device, id, time.Now().Unix())
}

func recordAt(dir, device, id string, played int64) error {
	if !ValidID(id) || played <= 0 {
		return unavailable
	}
	path, err := location(dir, device)
	if err != nil {
		return err
	}
	current, err := load(path)
	if err != nil {
		return err
	}
	latest := play{id, played}
	if len(current) > 0 && latest == current[0] {
		return nil
	}
	games := []play{latest}
	for _, p := range current {
		if p.ID != id {
			games = append(games, p)
		}
		if len(games) == Limit {
			break
		}
	}
	tmp, err := os.CreateTemp(dir, ".recent-")
	if err != nil {
		return unavailable
	}
	defer os.Remove(tmp.Name())
	writeErr := json.NewEncoder(tmp).Encode(state{Version: 1, Games: games})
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
