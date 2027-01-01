package runner

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
)

// RetroArch exposes slots 0 through 999 in the menu.
const reserved = "1000"
const suffix = ".iglo-auto"

func (s *Session) candidates(ctx context.Context, name string) (map[string]os.FileInfo, error) {
	found := make(map[string]os.FileInfo)
	err := fs.WalkDir(s.root.FS(), s.tree, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			if path == s.tree+"/3ds" || path == s.tree+"/snes" || path == s.tree+"/nes" || path == s.tree+"/fds" || strings.Count(path, "/") >= 3 {
				return fs.SkipDir
			}
			return nil
		}
		if d.Name() == name {
			info, err := d.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return checkpoint.ErrInvalid
			}
			found[path] = info
		}
		return nil
	})
	return found, err
}

// command.c command_iglo_checkpoint_save uses the actual slot path.
// tasks/task_save.c save_state_cb publishes by rename, even for equal bytes.
func (s *Session) publish(parent context.Context) error {
	if !s.HasCheckpoints() {
		return ErrNoSession
	}
	// A caller can cancel after sending. Finish observing its publication
	// before accepting another save.
	ctx, cancel := context.WithTimeout(s.life, s.timing.publish)
	defer cancel()
	name := s.stem + ".state" + suffix
	before, err := s.candidates(parent, name)
	if err != nil {
		return err
	}
	for _, info := range before {
		s.stateSize = max(s.stateSize, info.Size())
	}
	if err := s.store.CheckSpace(2 * s.stateSize); err != nil {
		return err
	}
	if err := s.send(parent, checkpointCommand); err != nil {
		return err
	}
	for {
		if err := delay(ctx, 25*time.Millisecond); err != nil {
			return err
		}
		if s.slot != "" {
			path := s.slot + suffix
			current, err := s.root.Lstat(path)
			if errors.Is(err, os.ErrNotExist) || err == nil && sameIdentity(before[path], current) {
				continue
			}
			if err != nil {
				return err
			}
		}
		after, err := s.candidates(ctx, name)
		if err != nil {
			return err
		}
		var slot string
		for path, info := range after {
			if sameIdentity(before[path], info) {
				continue
			}
			if slot != "" {
				return checkpoint.ErrInvalid
			}
			slot = strings.TrimSuffix(path, suffix)
		}
		if slot != "" {
			if s.slot != "" && slot != s.slot {
				return checkpoint.ErrInvalid
			}
			s.slot = slot
			s.stateSize = after[slot+suffix].Size()
			if err := ctx.Err(); err != nil {
				return err
			}
			return parent.Err()
		}
	}
}

func (s *Session) load(ctx context.Context, id string, boot bool) error {
	if !s.HasCheckpoints() {
		return ErrNoSession
	}
	_, err := s.store.Get(s.game, id, s.core)
	if err != nil {
		return err
	}
	if err := s.store.CheckLoad(s.game, id); err != nil {
		return err
	}
	wasPaused := false
	if !boot {
		status, err := s.status(ctx)
		if err != nil {
			return err
		}
		if status == empty {
			return ErrNoSession
		}
		wasPaused = status == paused
	}
	undo := !boot && !s.pausedSinceLoad
	if undo || s.slot == "" {
		if err := s.publish(ctx); err != nil {
			return err
		}
	}
	if err := s.backups(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Clear a stale slot once. Later loads replace it by atomic rename.
	if !s.loaded {
		s.removeReserved()
	}
	// Copy before the undo entry can evict the selected state.
	if err := s.store.CopyState(s.game, id, s.core, s.slot+reserved); err != nil {
		return err
	}
	s.loaded = true
	if undo {
		if _, err := s.store.Add(s.game, s.slot+suffix, checkpoint.Undo, "", s.core, time.Now()); err != nil {
			return err
		}
	}
	if err := s.store.CheckSpace(s.stateSize); err != nil {
		return err
	}
	// command.c command_load_state_slot acknowledges the request only.
	// tasks/task_save.c task_load_handler reads the file later.
	_, err = s.reply(ctx, loaded)
	s.pausedSinceLoad = err == nil && wasPaused
	return err
}

func sameIdentity(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b)
}

func unchanged(a, b os.FileInfo) bool {
	return sameIdentity(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func (s *Session) removeReserved() {
	if s.slot == "" {
		return
	}
	if err := s.root.Remove(s.slot + reserved); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Print("Could not remove RetroArch slot 1000.")
	}
}

func (s *Session) backups(ctx context.Context) error {
	dir := "checkpoints/" + s.game + "/backups"
	if err := s.root.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if info, err := s.root.Lstat(dir); err != nil || !info.IsDir() {
		return checkpoint.ErrInvalid
	}

	saves, err := s.candidates(ctx, s.stem+".srm")
	if err != nil {
		return err
	}
	local := filepath.Join(filepath.Dir(s.slot), s.stem+".srm")
	if battery := saves[local]; battery != nil {
		saves = map[string]os.FileInfo{local: battery}
	}
	for path := range saves {
		if err := s.backup(ctx, dir, path); err != nil {
			return err
		}
	}
	return nil
}

const backupTime = "20060102T150405.000000000Z"
const firstSuffix = ".first.srm"

func (s *Session) backup(ctx context.Context, dir, path string) error {
	entries, err := fs.ReadDir(s.root.FS(), dir)
	if err != nil {
		return err
	}
	var first, other []string
	var newest string

	// ReadDir sorts timestamps across both groups.
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		ext := ".srm"
		group := &other
		if strings.HasSuffix(e.Name(), firstSuffix) {
			ext = firstSuffix
			group = &first
		}
		stamp, ok := strings.CutSuffix(e.Name(), ext)
		if !ok {
			continue
		}
		if _, err := time.Parse(backupTime, stamp); err != nil {
			continue
		}
		newest = dir + "/" + e.Name()
		*group = append(*group, newest)
	}
	tmp := dir + "/.battery-" + rand.Text()
	defer s.root.Remove(tmp)
	var emptyFile os.FileInfo
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			if err := delay(ctx, 25*time.Millisecond); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := s.root.Lstat(path)
		if err == nil && info.Mode().IsRegular() && info.Size() == 0 {
			if attempt == 0 {
				emptyFile = info
			}
			if !unchanged(emptyFile, info) {
				emptyFile = nil
			}
			continue
		}
		emptyFile = nil
		equal, err := s.copyBattery(ctx, path, tmp, newest)
		if err == errUnchangedDisk {
			return nil
		}
		if errors.Is(err, ErrBusy) || errors.Is(err, os.ErrNotExist) {
			s.root.Remove(tmp)
			continue
		}
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if equal && (s.firstBattery || strings.HasSuffix(newest, firstSuffix)) {
			s.firstBattery = true
			return nil
		}
		src, ext, group, limit := tmp, ".srm", other, 10
		if !s.firstBattery {
			ext, group, limit = firstSuffix, first, 50
			// Promote an identical copy from the previous session.
			if equal {
				src = newest
			}
		}
		name := dir + "/" + time.Now().UTC().Format(backupTime) + ext
		if err := s.root.Rename(src, name); err != nil {
			return err
		}
		s.firstBattery = true
		for len(group) >= limit {
			if err := s.root.Remove(group[0]); err != nil {
				return err
			}
			group = group[1:]
		}
		return nil
	}
	if emptyFile != nil {
		if !s.logged["empty battery"] {
			log.Print("Skipping empty RetroArch battery save.")
			s.logged["empty battery"] = true
		}
		return nil
	}
	return ErrBusy
}

var errUnchangedDisk = errors.New("unchanged disk")

// RetroArch truncates the live file before writing changed battery memory.
func (s *Session) copyBattery(ctx context.Context, path, tmp, newest string) (bool, error) {
	const flags = os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	src, err := s.root.OpenFile(path, flags, 0)
	if err != nil {
		return false, err
	}
	defer src.Close()
	before, err := src.Stat()
	if err != nil || !before.Mode().IsRegular() {
		return false, checkpoint.ErrInvalid
	}
	if before.Size() == 0 {
		return false, ErrBusy
	}
	if s.disk != nil {
		changed, err := s.disk.Changed(src, before.Size())
		after, statErr := s.root.Lstat(path)
		if statErr != nil || !unchanged(before, after) {
			return false, ErrBusy
		}
		if err != nil {
			return false, err
		}
		if !changed {
			return false, errUnchangedDisk
		}
	}
	if err := s.store.CheckSpace(s.stateSize + before.Size()); err != nil {
		return false, err
	}
	dst, err := s.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false, err
	}
	sum := sha256.New()
	_, err = io.CopyN(io.MultiWriter(dst, sum), batteryReader{ctx, src}, before.Size())
	if err == nil {
		err = dst.Sync()
	}
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err == io.EOF {
		return false, ErrBusy
	}
	if err != nil {
		return false, err
	}
	after, err := s.root.Lstat(path)
	if err != nil || !unchanged(before, after) {
		return false, ErrBusy
	}
	if newest == "" {
		return false, nil
	}
	prev, err := s.root.OpenFile(newest, flags, 0)
	if err != nil {
		return false, err
	}
	defer prev.Close()
	info, err := prev.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false, checkpoint.ErrInvalid
	}
	if before.Size() != info.Size() {
		return false, nil
	}
	old := sha256.New()
	if _, err := io.CopyN(old, batteryReader{ctx, prev}, info.Size()); err != nil {
		return false, err
	}
	return bytes.Equal(sum.Sum(nil), old.Sum(nil)), nil
}

type batteryReader struct {
	ctx  context.Context
	file *os.File
}

func (r batteryReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.file.Read(p)
}
