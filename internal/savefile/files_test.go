package savefile

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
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
	if len(list) != Limit-1 {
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

func TestDamagedRestore(t *testing.T) {
	for _, n := range []int{0, 7} {
		s := fixture(t)
		old, err := s.Read(false)
		must(t, err)
		id, err := s.Replace(old, old.Data, "gift", "event")
		must(t, err)
		broken := bytes.Repeat([]byte{9}, n)
		must(t, os.WriteFile(s.Profile+"/event-saves/nds/"+s.Name, broken, 0600))
		must(t, s.Restore(id))
		matches, err := filepath.Glob(s.Profile + "/save-backups/game/damaged-*.srm")
		must(t, err)
		if len(matches) != 1 {
			t.Fatal(matches)
		}
		b, err := os.ReadFile(matches[0])
		must(t, err)
		restored, err := s.Read(true)
		must(t, err)
		if !bytes.Equal(b, broken) || !bytes.Equal(restored.Data, old.Data) {
			t.Fatal("restore lost data")
		}
	}
}

func TestPartialBackups(t *testing.T) {
	s := fixture(t)
	old, err := s.Read(false)
	must(t, err)
	id, err := s.Replace(old, old.Data, "gift", "event")
	must(t, err)
	dir := s.Profile + "/save-backups/game/"
	must(t, os.WriteFile(dir+"bad.json", []byte("{"), 0600))
	must(t, os.Symlink("bad.json", dir+"link.json"))
	must(t, os.WriteFile(dir+"bad.srm", nil, 0600))
	list, err := s.Backups()
	must(t, err)
	if len(list) != 1 || list[0].ID != id {
		t.Fatal(list)
	}
	must(t, s.Restore(id))
	now, err := s.Read(true)
	must(t, err)
	_, err = s.Replace(now, old.Data, "gift", "event")
	must(t, err)
	for i := 4; i < Limit; i++ {
		must(t, os.WriteFile(dir+fmt.Sprint(i)+".srm", nil, 0600))
	}
	if _, err = s.Replace(now, old.Data, "gift", "event"); err != ErrLimit {
		t.Fatal(err)
	}
}

func TestCrashRecovery(t *testing.T) {
	for _, op := range []string{"first", "apply", "restore"} {
		t.Run(op, func(t *testing.T) {
			for stop := 1; stop < 40; stop++ {
				s := fixture(t)
				main, err := s.Read(false)
				must(t, err)
				old := main
				next := bytes.Repeat([]byte{1}, s.Size)
				var id string
				if op != "first" {
					id, err = s.Replace(main, next, "gift", "event")
					must(t, err)
					old, err = s.Read(true)
					must(t, err)
					next = main.Data
				}
				var steps []string
				synced := false
				s.syncBackup = func(d *os.Root) error {
					if !s.current(d, "save-backups", s.Game) {
						t.Fatal("wrong sync directory")
					}
					if err := syncDir(d); err != nil {
						return err
					}
					synced = true
					return nil
				}
				s.fault = func(step string) error {
					if step == "publish" && !synced {
						t.Fatal("swap before backup sync")
					}
					steps = append(steps, step)
					if len(steps) == stop {
						panic("crash")
					}
					return nil
				}
				crashed := func() (crashed bool) {
					defer func() {
						if v := recover(); v == "crash" {
							crashed = true
						} else if v != nil {
							panic(v)
						}
					}()
					must(t, Guard(s.Profile, func() error {
						if op == "restore" {
							return s.Restore(id)
						}
						_, err = s.Replace(old, next, "gift", "event")
						return err
					}))
					return false
				}()
				if !crashed {
					sync := slices.Index(steps, "backup synced")
					if sync < 0 || sync >= slices.Index(steps, "publish") || !slices.Contains(steps, "metadata rename") || op == "first" && !slices.Contains(steps, "linked") {
						t.Fatal(steps)
					}
					return
				}
				s = Store{Profile: s.Profile, Name: s.Name, Game: s.Game, Size: s.Size}
				must(t, Recover(s.Profile))
				must(t, Guard(s.Profile, func() error {
					now, e := s.Read(true)
					if op == "first" && e == ErrMissing {
						now = main
					} else if e != nil || !bytes.Equal(now.Data, old.Data) && !bytes.Equal(now.Data, next) {
						t.Fatal(steps, e)
					}
					if _, e = s.Backups(); e != nil {
						return e
					}
					backup, e := s.Replace(now, next, "gift", "event")
					if e != nil {
						return e
					}
					return s.Restore(backup)
				}))
				for _, dir := range []string{"/event-saves/nds/", "/save-backups/game/"} {
					files, e := filepath.Glob(s.Profile + dir + ".iglo-*")
					must(t, e)
					if len(files) > 0 {
						t.Fatal(steps, files)
					}
				}
				current, e := s.Read(false)
				must(t, e)
				if !os.SameFile(main.info, current.info) || !bytes.Equal(current.Data, main.Data) || !current.info.ModTime().Equal(main.info.ModTime()) {
					t.Fatal("main changed")
				}
			}
			t.Fatal("missing final step")
		})
	}
}

func TestRecoverEdit(t *testing.T) {
	s := fixture(t)
	marker := s.Profile + ".admission"
	must(t, Guard(s.Profile, func() error {
		if Recover(s.Profile) != ErrBusy {
			t.Fatal("live edit cleared")
		}
		return nil
	}))
	must(t, os.Link(s.Profile+".edit", marker))
	dir := s.Profile + "/event-saves/nds/"
	must(t, os.MkdirAll(dir, 0700))
	must(t, os.WriteFile(dir+s.Name, make([]byte, s.Size), 0600))
	must(t, os.Link(dir+s.Name, dir+".iglo-gift-"+rand.Text()))
	must(t, Recover(s.Profile))
	_, err := s.Read(true)
	must(t, err)
	must(t, os.Mkdir(marker, 0700))
	defer os.Remove(marker)
	generation := marker + "/" + strings.Repeat("a", 32)
	must(t, os.Mkdir(generation, 0700))
	defer os.Remove(generation)
	if Recover(s.Profile) == nil {
		t.Fatal("accepted session")
	}
	_, err = os.Stat(generation)
	must(t, err)
}

func TestDirectoryOwner(t *testing.T) {
	s := fixture(t)
	old, err := s.Read(false)
	must(t, err)
	var dirs []os.FileInfo
	s.chown = func(f *os.File, uid, gid int) error {
		info, err := f.Stat()
		must(t, err)
		if !info.IsDir() || uid != os.Getuid() || gid != int(old.info.Sys().(*syscall.Stat_t).Gid) {
			t.Fatal(info, uid, gid)
		}
		dirs = append(dirs, info)
		if len(dirs) == 1 {
			return syscall.EIO
		}
		return nil
	}
	if _, err = s.Replace(old, old.Data, "gift", "event"); !errors.Is(err, syscall.EIO) {
		t.Fatal(err)
	}
	_, err = s.Replace(old, old.Data, "gift", "event")
	must(t, err)
	if len(dirs) != 5 || !os.SameFile(dirs[0], dirs[1]) {
		t.Fatal(dirs)
	}
	for i, path := range []string{"save-backups", "save-backups/game", "event-saves", "event-saves/nds"} {
		info, err := os.Stat(s.Profile + "/" + path)
		must(t, err)
		if !os.SameFile(info, dirs[i+1]) {
			t.Fatal(path)
		}
	}
}

func TestDirectoryGroup(t *testing.T) {
	s := fixture(t)
	d, err := os.OpenRoot(s.Profile)
	must(t, err)
	defer d.Close()
	must(t, d.Mkdir("event-saves", 0700))
	target, err := d.Stat(".")
	must(t, err)
	// Model a save with the same user and a different group.
	target.Sys().(*syscall.Stat_t).Gid = 123456
	s.fault = func(step string) error {
		if step == "directory owner" {
			t.Fatal("attempted to change the group")
		}
		return nil
	}
	child, err := s.child(d, "event-saves", target)
	must(t, err)
	child.Close()
}

func TestHealFailure(t *testing.T) {
	for _, kind := range []string{"mode", "file", "link"} {
		t.Run(kind, func(t *testing.T) {
			s := fixture(t)
			main, err := s.Read(false)
			must(t, err)
			id, err := s.Replace(main, main.Data, "gift", "event")
			must(t, err)
			path := s.Profile + "/save-backups"
			switch kind {
			case "mode":
				must(t, os.Chmod(path, 0755))
			case "file":
				must(t, os.Rename(path, path+".old"))
				must(t, os.WriteFile(path, nil, 0600))
			case "link":
				must(t, os.Rename(path, path+".old"))
				must(t, os.Symlink(path+".old", path))
			}
			marker := s.Profile + ".admission"
			must(t, os.WriteFile(s.Profile+".edit", nil, 0600))
			must(t, os.Link(s.Profile+".edit", marker))
			var logs bytes.Buffer
			prev := log.Writer()
			log.SetOutput(&logs)
			defer log.SetOutput(prev)
			must(t, Recover(s.Profile))
			if _, err := os.Lstat(marker); !os.IsNotExist(err) || strings.Count(logs.String(), "\n") != 1 || strings.Contains(logs.String(), s.Profile) {
				t.Fatal(err, logs.String())
			}
			_, err = EditProfile(s.Profile, s.Name, main.Digest(), s.Size, func(data []byte) ([]byte, error) { data[0]++; return data, nil })
			must(t, err)
			event, err := s.Read(true)
			must(t, err)
			if _, err = s.Replace(event, event.Data, "gift", "event"); err == nil {
				t.Fatal("unsafe apply")
			}
			must(t, os.WriteFile(s.Profile+"/event-saves/nds/"+s.Name, nil, 0600))
			if s.Restore(id) == nil {
				t.Fatal("unsafe restore")
			}
		})
	}
}

func TestGuardDeadEdit(t *testing.T) {
	s := fixture(t)
	marker := s.Profile + ".admission"
	must(t, os.WriteFile(s.Profile+".edit", nil, 0600))
	must(t, os.Link(s.Profile+".edit", marker))
	must(t, os.MkdirAll(s.Profile+"/event-saves/nds", 0700))
	tmp := s.Profile + "/event-saves/nds/.iglo-gift-" + rand.Text()
	must(t, os.WriteFile(tmp, nil, 0600))
	must(t, Guard(s.Profile, func() error {
		if _, err := os.Stat(tmp); !os.IsNotExist(err) {
			t.Fatal("temp remained")
		}
		_, err := os.Stat(marker)
		return err
	}))
	must(t, os.Mkdir(marker, 0700))
	defer os.Remove(marker)
	if Guard(s.Profile, nil) != ErrBusy {
		t.Fatal("session taken over")
	}
}

func TestDamagedRotation(t *testing.T) {
	s := fixture(t)
	main, err := s.Read(false)
	must(t, err)
	id, err := s.Replace(main, main.Data, "gift", "event")
	must(t, err)
	dir := s.Profile + "/save-backups/game/"
	for i := 1; i < Limit; i++ {
		must(t, os.WriteFile(dir+fmt.Sprint(i)+".srm", main.Data, 0600))
	}
	for i, want := range []string{"1", "12", "123", "1234", "12345", "12345", "23456", "34567"} {
		n := "12345367"[i]
		if n == '7' {
			// A profile from before the cap can already contain six copies.
			path := dir + "damaged-" + rand.Text() + ".srm"
			must(t, os.WriteFile(path, []byte("1"), 0600))
			must(t, os.Chtimes(path, time.Unix(1, 0), time.Unix(1, 0)))
		}
		must(t, os.WriteFile(s.Profile+"/event-saves/nds/"+s.Name, []byte{n}, 0600))
		must(t, s.Restore(id))
		files, err := filepath.Glob(dir + "damaged-*.srm")
		must(t, err)
		var got []byte
		for _, file := range files {
			b, err := os.ReadFile(file)
			must(t, err)
			got = append(got, b...)
			when := time.Unix(int64(b[0]), 0)
			must(t, os.Chtimes(file, when, when))
		}
		slices.Sort(got)
		if string(got) != want {
			t.Fatalf("after %c got %s, want %s", n, got, want)
		}
	}
	if s.Restore(id) != ErrLimit {
		t.Fatal("normal backup limit lost")
	}
	must(t, os.Remove(dir+"1.srm"))
	must(t, s.Restore(id))
}
