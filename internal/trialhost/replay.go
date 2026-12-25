package trialhost

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
)

const (
	replayWindow = 7 * 24 * time.Hour
	replayLimit  = 8192
)

var replayName = regexp.MustCompile(`^iglo-request-v1-[0-9a-f]{64}$`)

// remember runs only for a new attempt. The caller handles active retries
// before reaching the ledger. A failed provision still spends the ID.
func remember(dir, device, requestID string) error {
	return rememberAt(dir, device, requestID, time.Now(), replayLimit)
}

func rememberAt(dir, device, requestID string, now time.Time, limit int) error {
	if !filepath.IsAbs(dir) || dir == "/" || dir != filepath.Clean(dir) ||
		device == "" || len(device) > 128 || requestID == "" || len(requestID) > 128 ||
		strings.ContainsRune(device, 0) || strings.ContainsRune(requestID, 0) {
		return runner.ErrHost
	}
	// The supervisor owns this private directory outside the game profile.
	before, err := os.Lstat(dir)
	if err != nil || !before.IsDir() {
		return runner.ErrHost
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return runner.ErrHost
	}
	defer root.Close()
	folder, err := root.Open(".")
	if err != nil {
		return runner.ErrHost
	}
	defer folder.Close()
	info, err := folder.Stat()
	if err != nil || !os.SameFile(before, info) || info.Mode() != os.ModeDir|0700 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return runner.ErrHost
	}

	// Serialize expiry and capacity checks across supervisor processes. The
	// open directory owns the lock until Close. Never wait for another writer.
	if err := syscall.Flock(int(folder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return runner.ErrBusy
		}
		return runner.ErrHost
	}
	if err := pruneReplay(root, folder, now.Add(-replayWindow), limit); err != nil {
		return err
	}

	// Store neither the device nor the client request ID. The same request
	// cannot select a different game after the original session ends.
	digest := sha256.Sum256([]byte(device + "\x00" + requestID))
	name := "iglo-request-v1-" + hex.EncodeToString(digest[:])
	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return runner.ErrBusy
	}
	if err != nil {
		return runner.ErrHost
	}
	// The empty file's modification time starts the replay window. Both
	// the marker and its directory entry must be durable before provisioning.
	syncErr := file.Sync()
	if file.Close() != nil || syncErr != nil || folder.Sync() != nil {
		return runner.ErrHost
	}
	return nil
}

func pruneReplay(root *os.Root, folder *os.File, cutoff time.Time, limit int) error {
	var expired []string
	live := 0
	for {
		names, err := folder.Readdirnames(128)
		if err == io.EOF {
			break
		}
		if err != nil {
			return runner.ErrHost
		}
		for _, name := range names {
			if !replayName.MatchString(name) {
				continue
			}
			info, err := root.Lstat(name)
			if err != nil || info.Mode() != 0600 || info.Size() != 0 {
				return runner.ErrHost
			}
			stat := info.Sys().(*syscall.Stat_t)
			if stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 {
				return runner.ErrHost
			}
			if info.ModTime().After(cutoff) {
				live++
			} else {
				expired = append(expired, name)
			}
			if live+len(expired) > limit {
				return runner.ErrHost
			}
		}
	}
	// Do not change the directory while enumerating it. Remove only our
	// own expired markers. A full live set never evicts an unexpired ID.
	if live >= limit {
		return runner.ErrBusy
	}
	for _, name := range expired {
		if root.Remove(name) != nil {
			return runner.ErrHost
		}
	}
	return nil
}
