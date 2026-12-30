package savefile

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func fixture(t *testing.T) Store {
	s := Store{Profile: t.TempDir(), Name: "Game.srm", Size: 16, Game: "game"}
	must(t, os.MkdirAll(s.Profile+"/saves/nds", 0700))
	must(t, os.WriteFile(s.Profile+"/saves/nds/"+s.Name, make([]byte, s.Size), 0600))
	return s
}

func TestBackups(t *testing.T) {
	s := fixture(t)
	old, err := s.Read(false)
	must(t, err)
	updated := bytes.Repeat([]byte{1}, s.Size)
	id, err := s.Replace(old, updated, "azure-flute", "event")
	must(t, err)
	dir := s.Profile + "/save-backups/game/"
	for _, name := range []string{"", id + ".json", id + ".srm"} {
		info, err := os.Stat(dir + name)
		must(t, err)
		if info.Mode().Perm() != 0600 && name != "" || name == "" && info.Mode().Perm() != 0700 {
			t.Fatal(info.Mode())
		}
	}
	must(t, s.Restore(id))
	list, err := s.Backups()
	must(t, err)
	if len(list) != 2 || list[0].Reason != "restore" || list[1].ID != id || list[1].Reason != "event" {
		t.Fatal(list)
	}
	must(t, os.Remove(s.Profile+"/event-saves/nds/"+s.Name))
	must(t, s.Restore(list[0].ID))
	must(t, os.WriteFile(dir+id+".srm", updated, 0600))
	if !errors.Is(s.Restore(id), ErrBackup) {
		t.Fatal("damaged backup accepted")
	}
	now, err := s.Read(true)
	must(t, err)
	if !bytes.Equal(now.Data, updated) {
		t.Fatal("wrong restored save")
	}
	for i := 2; i < Limit; i++ {
		_, err = s.Replace(now, updated, "azure-flute", "event")
		must(t, err)
		now, err = s.Read(true)
		must(t, err)
	}
	if _, err = s.Replace(now, old.Data, "azure-flute", "event"); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	list, err = s.Backups()
	must(t, err)
	if len(list) != Limit {
		t.Fatal(len(list))
	}
	main, err := s.Read(false)
	must(t, err)
	if !os.SameFile(main.info, old.info) || !main.info.ModTime().Equal(old.info.ModTime()) || !bytes.Equal(main.Data, old.Data) {
		t.Fatal("main save touched")
	}
}

func TestSwapFailure(t *testing.T) {
	for _, step := range []string{"write", "file sync", "backup sync", "stage write", "stage sync", "check", "publish", "directory sync"} {
		t.Run(step, func(t *testing.T) {
			s := fixture(t)
			original, err := s.Read(false)
			must(t, err)
			_, err = s.Replace(original, original.Data, "azure-flute", "event")
			must(t, err)
			old, err := s.Read(true)
			must(t, err)
			staged := false
			s.fault = func(at string) error {
				if at == "backup sync" {
					staged = true
				}
				if at == step || staged && (step == "stage write" && at == "write" || step == "stage sync" && at == "file sync") {
					return syscall.EIO
				}
				return nil
			}
			_, err = s.Replace(old, bytes.Repeat([]byte{2}, s.Size), "azure-flute", "event")
			if !errors.Is(err, syscall.EIO) {
				t.Fatal(step, err)
			}
			for _, event := range []bool{false, true} {
				snap, err := s.Read(event)
				must(t, err)
				if !bytes.Equal(snap.Data, old.Data) {
					t.Fatal("save changed")
				}
			}
		})
	}
}

func TestHostileProfile(t *testing.T) {
	for _, kind := range []string{"symlink", "fifo", "hardlink", "directory link", "backup link", "short", "long", "swapped"} {
		t.Run(kind, func(t *testing.T) {
			s := fixture(t)
			main := s.Profile + "/saves/nds/" + s.Name
			old, err := s.Read(false)
			must(t, err)
			parent := s.Profile + "/event-saves/nds"
			file := filepath.Join(parent, s.Name)
			must(t, os.MkdirAll(parent, 0700))
			switch kind {
			case "symlink":
				must(t, os.Symlink("../../saves/nds/"+s.Name, file))
			case "hardlink":
				must(t, os.Link(main, file))
			case "fifo":
				must(t, syscall.Mkfifo(file, 0600))
			case "directory link":
				must(t, os.Remove(parent))
				must(t, os.Symlink("../saves/nds", parent))
			case "backup link":
				must(t, os.Symlink("saves", s.Profile+"/save-backups"))
			case "short":
				must(t, os.WriteFile(file, old.Data[1:], 0600))
			case "long":
				must(t, os.WriteFile(file, append(bytes.Clone(old.Data), 1), 0600))
			case "swapped":
				s.fault = func(at string) error {
					if at == "check" {
						must(t, os.Rename(main, main+".old"))
						must(t, os.WriteFile(main, old.Data, 0600))
					}
					return nil
				}
			}
			if kind == "backup link" || kind == "swapped" {
				if _, err = s.Replace(old, old.Data, "azure-flute", "event"); err == nil {
					t.Fatal("accepted unsafe swap")
				}
			} else if _, err = s.Read(true); err == nil || errors.Is(err, ErrMissing) {
				t.Fatal(kind, err)
			}
		})
	}
}

func TestGuardOwnership(t *testing.T) {
	s := fixture(t)
	path := s.Profile + ".admission"
	defer os.Remove(path)
	defer os.Remove(path + ".old")
	err := Guard(s.Profile, func() error {
		if Guard(s.Profile, nil) != ErrBusy {
			t.Fatal("second guard allowed")
		}
		must(t, os.Rename(path, path+".old"))
		return os.Mkdir(path, 0700)
	})
	if err != ErrChanged {
		t.Fatal(err)
	}
	_, err = os.Stat(path)
	must(t, err)
}

func TestDirectorySwap(t *testing.T) {
	for _, tree := range []string{"save-backups", "event-saves"} {
		s := fixture(t)
		old, err := s.Read(false)
		must(t, err)
		s.fault = func(step string) error {
			if tree == "save-backups" && step == "backup sync" || tree == "event-saves" && step == "publish" {
				dir := s.Profile + "/" + tree
				must(t, os.Rename(dir, dir+".old"))
				must(t, os.Symlink("saves", dir))
			}
			return nil
		}
		if _, err = s.Replace(old, bytes.Repeat([]byte{1}, s.Size), "azure-flute", "event"); err == nil {
			t.Fatal("directory replaced", tree)
		}
		main, err := s.Read(false)
		must(t, err)
		if !os.SameFile(main.info, old.info) || !bytes.Equal(main.Data, old.Data) {
			t.Fatal("main save changed")
		}
	}
}
