package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

type giftPatch func([]byte) ([]byte, error)

// editProfile takes the same admission marker as the direct launcher. The
// operator must also close any emulator that runs outside that launcher.
func editProfile(profile, name, expected string, patch giftPatch) (string, error) {
	if name == "" || filepath.Base(name) != name || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "/\\\r\n") {
		return "", fmt.Errorf("provide one save filename inside the profile saves directory")
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".sav", ".srm":
	default:
		return "", fmt.Errorf("the profile save must be a raw .sav or .srm file")
	}
	if !filepath.IsAbs(profile) || profile != filepath.Clean(profile) || profile == "/" {
		return "", fmt.Errorf("provide the absolute, canonical profile path")
	}
	dir := filepath.Join(profile, "saves", "nds")
	for _, path := range []string{profile, filepath.Join(profile, "saves"), dir} {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("cannot open profile directory %s", path)
		}
	}
	guard := profile + ".admission"
	if err := os.Mkdir(guard, 0700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf("the profile is active or awaiting reconciliation")
		}
		return "", fmt.Errorf("reserve profile: %w", err)
	}
	defer os.Remove(guard)

	path := filepath.Join(dir, name)
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("the save must be a regular file")
	}
	original, err := readExact(path, 512*1024)
	if err != nil {
		return "", err
	}
	changed, err := patch(original)
	if err != nil {
		return "", err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(original))
	if expected == "" {
		return "Validated Azure Flute import. To apply, rerun with -apply " + digest, nil
	}
	if expected != digest {
		return "", fmt.Errorf("the save changed since preview. Preview it again before applying")
	}

	backup, err := writeSynced(dir, ".iglo-original-*.bak", original, info)
	if err != nil {
		return "", fmt.Errorf("write save backup: %w", err)
	}
	// Flush the directory before swapping the save so the backup survives an
	// interruption between the two operations.
	d, err := os.Open(dir)
	if err != nil {
		return "", fmt.Errorf("open saves directory with backup at %s: %w", backup, err)
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		return "", fmt.Errorf("sync saves directory with backup at %s: %w", backup, err)
	}
	staged, err := writeSynced(dir, ".iglo-gift-*", changed, info)
	if err != nil {
		return "", fmt.Errorf("stage gift save with backup at %s: %w", backup, err)
	}
	defer os.Remove(staged)
	latestInfo, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, latestInfo) {
		return "", fmt.Errorf("the original save was replaced during import. Backup: %s", backup)
	}
	latest, err := readExact(path, len(original))
	if err != nil || !bytes.Equal(original, latest) {
		return "", fmt.Errorf("the original save changed during import. Backup: %s", backup)
	}
	if err := os.Rename(staged, path); err != nil {
		return "", fmt.Errorf("replace save with backup at %s: %w", backup, err)
	}
	if err := d.Sync(); err != nil {
		return "", fmt.Errorf("the save was replaced but directory sync failed. Backup: %s: %w", backup, err)
	}
	return "Queued the Azure Flute in the profile save. Backup: " + backup, nil
}

func writeSynced(dir, pattern string, data []byte, original os.FileInfo) (string, error) {
	file, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	name := file.Name()
	info, err := file.Stat()
	if err == nil {
		before := original.Sys().(*syscall.Stat_t)
		current := info.Sys().(*syscall.Stat_t)
		if before.Uid != current.Uid || before.Gid != current.Gid {
			err = file.Chown(int(before.Uid), int(before.Gid))
		}
	}
	if err == nil {
		err = file.Chmod(original.Mode().Perm() & 0600)
	}
	if err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	err = errors.Join(err, file.Close())
	if err != nil {
		os.Remove(name)
		return "", err
	}
	return name, nil
}
