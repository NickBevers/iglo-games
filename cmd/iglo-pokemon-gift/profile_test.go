package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditProfile(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "Iglo game session")
	dir := filepath.Join(profile, "saves", "nds")
	name := "Platinum.srm"
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	original := make([]byte, 512*1024)
	original[0] = 1
	updated := bytes.Clone(original)
	updated[0] = 2
	write := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	checkFile := func(path string, want []byte) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("unexpected contents in %s, error %v", path, err)
		}
	}
	patch := func(data []byte) ([]byte, error) {
		if !bytes.Equal(data, original) {
			return nil, fmt.Errorf("unexpected source save")
		}
		return updated, nil
	}
	write(original)
	hash := fmt.Sprintf("%x", sha256.Sum256(original))
	guard := profile + ".admission"
	if err := os.Mkdir(guard, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := editProfile(profile, name, hash, patch); err == nil {
		t.Fatal("an existing launcher admission should block the importer")
	}
	if err := os.Remove(guard); err != nil {
		t.Fatal(err)
	}
	if message, err := editProfile(profile, name, "", patch); err != nil || !strings.Contains(message, hash) {
		t.Fatalf("unexpected preview: %q, error %v", message, err)
	}
	checkFile(path, original)
	if _, err := editProfile(profile, name, "stale", patch); err == nil {
		t.Fatal("a stale preview should prevent writing")
	}
	if _, err := editProfile(profile, "../Platinum.srm", hash, patch); err == nil {
		t.Fatal("invalid save path should be rejected")
	}
	message, err := editProfile(profile, name, hash, patch)
	if err != nil {
		t.Fatal(err)
	}
	_, backup, ok := strings.Cut(message, "Backup: ")
	if !ok {
		t.Fatalf("expected backup path in %q", message)
	}
	checkFile(path, updated)
	checkFile(backup, original)
	if _, err := os.Stat(guard); !os.IsNotExist(err) {
		t.Fatalf("guard remained after completion: %v", err)
	}
}
