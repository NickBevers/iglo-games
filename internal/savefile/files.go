// Package savefile edits one battery save under an exclusive profile guard.
package savefile

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

var (
	ErrMissing     = errors.New("save_missing")
	ErrChanged     = errors.New("save_changed")
	ErrUnsupported = errors.New("save_unsupported")
	ErrBackup      = errors.New("backup_missing")
	ErrLimit       = errors.New("backup limit reached")
	ErrBusy        = errors.New("session_busy")
)

type Store struct {
	Profile, Game, Name, Folder string
	Size                        int
	fault                       func(string) error
	chown                       func(*os.File, int, int) error
	syncBackup                  func(*os.Root) error
}

type Snapshot struct {
	Data  []byte
	info  os.FileInfo
	event bool
}

func (s Snapshot) Digest() string { return fmt.Sprintf("%x", sha256.Sum256(s.Data)) }

func syncDir(root *os.Root) error {
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func owner(f *os.File, info, original os.FileInfo) error {
	a, b := info.Sys().(*syscall.Stat_t), original.Sys().(*syscall.Stat_t)
	if a.Uid == b.Uid && a.Gid == b.Gid {
		return nil
	}
	return f.Chown(int(b.Uid), int(b.Gid))
}

// Pin each component. Never follow a link back into another save tree.
func (s Store) child(parent *os.Root, name string, create os.FileInfo) (*os.Root, error) {
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
		return nil, ErrUnsupported
	}
	made := false
	if create != nil {
		err := parent.Mkdir(name, 0700)
		if err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		made = err == nil
	}
	before, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() {
		return nil, ErrUnsupported
	}
	f, err := parent.OpenFile(name, syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) {
		return nil, ErrChanged
	}
	if create != nil && info.Mode() != os.ModeDir|0700 {
		return nil, ErrUnsupported
	}
	if create != nil {
		target := create.Sys().(*syscall.Stat_t)
		actual := info.Sys().(*syscall.Stat_t)
		changeOwner := actual.Uid != target.Uid || s.chown != nil
		if changeOwner {
			if int(actual.Uid) != os.Geteuid() {
				return nil, ErrChanged
			}
			if err = s.step("directory owner"); err != nil {
				return nil, err
			}
			if s.chown != nil {
				err = s.chown(f, int(target.Uid), int(target.Gid))
			} else {
				err = owner(f, info, create)
			}
			if err != nil {
				return nil, err
			}
		}
		if made || changeOwner {
			if err = f.Sync(); err != nil {
				return nil, err
			}
			if err = syncDir(parent); err != nil {
				return nil, err
			}
		}
	}
	return os.OpenRoot(fmt.Sprintf("/dev/fd/%d", f.Fd()))
}

func (s Store) dir(tree, sub string, create os.FileInfo) (*os.Root, error) {
	parent, err := os.OpenRoot(filepath.Dir(s.Profile))
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	root, err := s.child(parent, filepath.Base(s.Profile), nil)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	p, err := s.child(root, tree, create)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	d, err := s.child(p, sub, create)
	if err != nil {
		return nil, err
	}
	// Restore also writes damaged copies through an existing backup directory.
	if tree == "save-backups" && create == nil {
		for _, folder := range []*os.Root{p, d} {
			info, err := folder.Stat(".")
			if err != nil || info.Mode() != os.ModeDir|0700 {
				d.Close()
				return nil, ErrUnsupported
			}
		}
	}
	return d, nil
}

func (s Store) current(d *os.Root, tree, sub string) bool {
	fresh, err := s.dir(tree, sub, nil)
	if err != nil {
		return false
	}
	defer fresh.Close()
	a, err := fresh.Stat(".")
	if err != nil {
		return false
	}
	b, err := d.Stat(".")
	return err == nil && os.SameFile(a, b)
}

func read(d *os.Root, name string, size int) (Snapshot, error) {
	return readFile(d, name, size, true)
}

func readFile(d *os.Root, name string, size int, exact bool) (Snapshot, error) {
	var zero Snapshot
	if filepath.Base(name) != name || name == "." || name == ".." || name == "" {
		return zero, ErrUnsupported
	}
	before, err := d.Lstat(name)
	if err != nil {
		return zero, err
	}
	if !before.Mode().IsRegular() || before.Sys().(*syscall.Stat_t).Nlink != 1 || before.Size() > int64(size) || exact && before.Size() != int64(size) {
		return zero, ErrUnsupported
	}
	f, err := d.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return zero, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) {
		return zero, ErrChanged
	}
	b, err := io.ReadAll(io.LimitReader(f, before.Size()+1))
	if err != nil {
		return zero, err
	}
	after, err := d.Lstat(name)
	if err != nil || !os.SameFile(info, after) || !before.ModTime().Equal(after.ModTime()) || after.Sys().(*syscall.Stat_t).Nlink != 1 || int64(len(b)) != before.Size() || after.Size() != before.Size() {
		return zero, ErrChanged
	}
	return Snapshot{Data: b, info: info}, nil
}

func (s Store) folder() string {
	if s.Folder == "" {
		return "nds"
	}
	return s.Folder
}

func (s Store) Read(event bool) (Snapshot, error) {
	return s.snapshot(event, true)
}

func (s Store) snapshot(event, exact bool) (Snapshot, error) {
	tree := "saves"
	if event {
		tree = "event-saves"
	}
	d, err := s.dir(tree, s.folder(), nil)
	var snap Snapshot
	if err == nil {
		defer d.Close()
		snap, err = readFile(d, s.Name, s.Size, exact)
	}
	if errors.Is(err, os.ErrNotExist) {
		err = ErrMissing
	}
	snap.event = event
	return snap, err
}

func (s Store) Unchanged(old Snapshot) bool {
	latest, err := s.snapshot(old.event, false)
	return err == nil && os.SameFile(old.info, latest.info) && old.info.ModTime().Equal(latest.info.ModTime()) && bytes.Equal(latest.Data, old.Data)
}

func (s Store) HasEvent() bool {
	d, err := s.dir("event-saves", s.folder(), nil)
	if err != nil {
		return false
	}
	defer d.Close()
	st, err := d.Lstat(s.Name)
	return err == nil && st.Mode().IsRegular() && st.Sys().(*syscall.Stat_t).Nlink == 1
}

func (s Store) step(name string) error {
	if s.fault != nil {
		return s.fault(name)
	}
	return nil
}

func (s Store) write(d *os.Root, name string, data []byte, original os.FileInfo) (info os.FileInfo, err error) {
	f, err := d.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, f.Close())
		if err != nil {
			d.Remove(name)
		}
	}()
	if info, err = f.Stat(); err != nil {
		return nil, err
	}
	if err = s.step("write"); err != nil {
		return nil, err
	}
	if _, err = f.Write(data); err != nil {
		return nil, err
	}
	if err = owner(f, info, original); err != nil {
		return nil, err
	}
	if err = f.Chmod(0600); err != nil {
		return nil, err
	}
	if err = s.step("file sync"); err != nil {
		return nil, err
	}
	return info, f.Sync()
}

func (s Store) swap(original Snapshot, updated []byte, event bool) (err error) {
	if len(updated) != s.Size {
		return ErrUnsupported
	}
	tree := "saves"
	var create os.FileInfo
	if event {
		tree = "event-saves"
		create = original.info
	}
	d, err := s.dir(tree, s.folder(), create)
	if err != nil {
		return err
	}
	defer d.Close()
	tmp := ".iglo-gift-" + rand.Text()
	staged, err := s.write(d, tmp, updated, original.info)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			d.Remove(tmp)
		}
	}()
	if err = s.step("check"); err != nil {
		return err
	}
	if err = s.step("publish"); err != nil {
		return err
	}
	if original.Data != nil && !s.Unchanged(original) {
		return ErrChanged
	}
	check, err := read(d, tmp, s.Size)
	if err != nil || !os.SameFile(check.info, staged) || !bytes.Equal(check.Data, updated) {
		return ErrChanged
	}
	if !s.current(d, tree, s.folder()) {
		return ErrChanged
	}
	first := event && !original.event
	if first {
		// Publish without replacing a copy that appeared since preview.
		if err = d.Link(tmp, s.Name); errors.Is(err, os.ErrExist) {
			return ErrChanged
		}
		if err != nil {
			return err
		}
		if err = s.step("linked"); err == nil {
			err = d.Remove(tmp)
		}
	} else {
		info, e := d.Lstat(s.Name)
		if e != nil || !os.SameFile(info, original.info) {
			return ErrChanged
		}
		if err = d.Rename(tmp, s.Name); err != nil {
			return err
		}
	}
	if err == nil {
		err = s.step("directory sync")
	}
	if err == nil {
		err = syncDir(d)
	}
	if err == nil {
		return nil
	}
	// Undo a failed commit only while our replacement is still installed.
	current, e := d.Lstat(s.Name)
	if e != nil || !os.SameFile(staged, current) {
		return err
	}
	if first {
		e = d.Remove(s.Name)
	} else {
		rollback := ".iglo-undo-" + rand.Text()
		if _, e = s.write(d, rollback, original.Data, original.info); e == nil {
			defer d.Remove(rollback)
			e = d.Rename(rollback, s.Name)
		}
	}
	return errors.Join(err, e, syncDir(d))
}

// EditProfile retains the operator CLI's explicit main save import.
func EditProfile(profile, name, expected string, size int, patch func([]byte) ([]byte, error)) (string, error) {
	ext := strings.ToLower(filepath.Ext(name))
	if filepath.Base(name) != name || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "/\\\r\n") || ext != ".srm" && ext != ".sav" {
		return "", ErrUnsupported
	}
	s := Store{Profile: profile, Name: name, Size: size}
	var message string
	guard := Guard
	if expected == "" {
		guard = Preview
	}
	err := guard(profile, func() error {
		snap, err := s.Read(false)
		if err != nil {
			return err
		}
		changed, err := patch(bytes.Clone(snap.Data))
		if err != nil {
			return err
		}
		if expected == "" {
			if !s.Unchanged(snap) {
				return ErrChanged
			}
			message = "Validated Azure Flute import. To apply, rerun with -apply " + snap.Digest()
			return nil
		}
		if expected != snap.Digest() {
			return fmt.Errorf("the save changed since preview. Preview it again before applying")
		}
		d, err := s.dir("saves", "nds", nil)
		if err != nil {
			return err
		}
		defer d.Close()
		file := ".iglo-original-" + rand.Text() + ".bak"
		if _, err = s.write(d, file, snap.Data, snap.info); err != nil {
			return err
		}
		backup := filepath.Join(profile, "saves", "nds", file)
		if err = syncDir(d); err == nil {
			err = s.swap(snap, changed, false)
		}
		if err != nil {
			return fmt.Errorf("import failed. Backup: %s: %w", backup, err)
		}
		message = "Queued the Azure Flute in the profile save. Backup: " + backup
		return nil
	})
	return message, err
}
