package checkpoint

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"
	"time"
)

func owned(info os.FileInfo, uid uint32, dir bool) bool {
	st := info.Sys().(*syscall.Stat_t)
	if st.Uid != uid {
		return false
	}
	if dir {
		return info.IsDir() && info.Mode()&0500 == 0500
	}
	return info.Mode().IsRegular() && info.Mode()&0400 != 0
}

func ownedDir(dir *os.Root, uid uint32) bool {
	info, err := dir.Stat(".")
	return err == nil && owned(info, uid, true)
}

type Times struct{ Save, Latest, Manual, Auto time.Time }

// Times reads without taking the writer lock.
func (s *Store) Times(game, battery string, uid uint32, n64 bool, disk *DiskImage) (Times, error) {
	var result Times
	batteryDir := path.Dir(battery)
	if (batteryDir == "saves/fds/FCEUmm") != (disk != nil) {
		return result, ErrInvalid
	}
	if !validGame(game) || !fs.ValidPath(battery) || batteryDir == "." {
		return result, ErrInvalid
	}
	d, err := walkDirectory(s.root, batteryDir, false, &uid)
	if err == nil {
		result.Save, err = batteryTime(d, path.Base(battery), uid, n64, path.Base(batteryDir) == "FCEUmm" && disk == nil, disk)
		d.Close()
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return result, err
	}
	dir, err := walkDirectory(s.root, "checkpoints/"+game, false, &uid)
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	defer dir.Close()
	entries, _, err := scanEntries(dir, &uid)
	limit := time.Now().Add(24 * time.Hour)
	for _, e := range entries {
		at := e.Created.UTC()
		if at.After(limit) {
			return result, ErrInvalid
		}
		if result.Latest.IsZero() {
			result.Latest = at
		}
		if e.Kind == Manual && result.Manual.IsZero() {
			result.Manual = at
		}
		if e.Kind != Manual && result.Auto.IsZero() {
			result.Auto = at
		}
	}
	return result, err
}

func validCompanion(dir *os.Root, name string, uid uint32) bool {
	if strings.HasPrefix(name, ".tmp-") || strings.HasSuffix(name, ".state") {
		return true
	}
	if name != "backups" {
		return false
	}
	info, err := dir.Lstat(name)
	return errors.Is(err, os.ErrNotExist) || err == nil && owned(info, uid, true)
}
