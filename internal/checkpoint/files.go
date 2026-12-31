package checkpoint

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"
	"time"
)

// Root can follow links inside the profile. Check the opened inode too.
func checked(root *os.Root, name string, dir bool) (*os.File, os.FileInfo, error) {
	return checkedOpen(root, name, dir, 0)
}

func checkedOpen(root *os.Root, name string, dir bool, extra int) (*os.File, os.FileInfo, error) {
	before, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	flags := extra | os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	if dir {
		flags |= syscall.O_DIRECTORY
	}
	if dir && !before.IsDir() || !dir && !before.Mode().IsRegular() {
		return nil, nil, ErrInvalid
	}
	f, err := root.OpenFile(name, flags, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) {
		f.Close()
		return nil, nil, ErrInvalid
	}
	return f, info, nil
}

func directory(root *os.Root, dir string, create bool) (*os.Root, error) {
	return walkDirectory(root, dir, create, nil)
}

func walkDirectory(root *os.Root, dir string, create bool, uid *uint32) (*os.Root, error) {
	current, err := root.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	if uid != nil && !ownedDir(current, *uid) {
		current.Close()
		return nil, ErrInvalid
	}
	if dir == "." {
		return current, nil
	}
	for part := range strings.SplitSeq(dir, "/") {
		next, err := child(current, part, create)
		current.Close()
		if err != nil {
			return nil, err
		}
		if uid != nil && !ownedDir(next, *uid) {
			next.Close()
			return nil, ErrInvalid
		}
		current = next
	}
	return current, nil
}

func child(root *os.Root, name string, create bool) (*os.Root, error) {
	if create {
		if err := root.Mkdir(name, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	f, info, err := checked(root, name, true)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if create && info.Mode() != os.ModeDir|0700 {
		return nil, ErrInvalid
	}
	// OpenRoot on the original name could block on a substituted FIFO.
	return os.OpenRoot(fmt.Sprintf("/dev/fd/%d", f.Fd()))
}

func parent(root *os.Root, name string) (*os.Root, error) {
	if !fs.ValidPath(name) || name == "." || strings.ContainsRune(name, 0) {
		return nil, ErrInvalid
	}
	return directory(root, path.Dir(name), false)
}

func lock(folder *os.File) error {
	deadline := time.Now().Add(time.Second)
	for {
		err := syscall.Flock(int(folder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func syncDir(dir *os.Root) error {
	f, err := dir.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// A growing source must not fill the profile. A short copy must not replace a save.
const maxState = 512 << 20

func publish(dir *os.Root, name string, src io.Reader, size int64) error {
	if size < 0 || size > maxState {
		return ErrInvalid
	}
	tmp := ".tmp-" + rand.Text()
	f, err := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(tmp)
	_, err = io.CopyN(f, src, size)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return dir.Rename(tmp, name)
}

func (s *Store) save(dir *os.Root, game, source, name string) error {
	p, err := parent(s.root, source)
	if err != nil {
		return err
	}
	defer p.Close()
	f, info, err := checked(p, path.Base(source), false)
	if err != nil {
		return err
	}
	defer f.Close()
	if info.Size() < 0 || info.Size() > maxState {
		return ErrInvalid
	}
	if err := s.CheckSpace(info.Size()); err != nil {
		return err
	}
	// A link shares permissions. Never chmod a profile supplied inode.
	if info.Mode() == 0600 && !strings.HasPrefix(source, "event-saves/") {
		err = s.root.Link(source, "checkpoints/"+game+"/"+name)
		if err == nil {
			linked, err := dir.Lstat(name)
			if err != nil || !os.SameFile(info, linked) {
				return ErrInvalid
			}
			return f.Sync()
		}
		if errors.Is(err, os.ErrExist) {
			return err
		}
	}
	if err := s.CheckSpace(2 * info.Size()); err != nil {
		return err
	}
	return publish(dir, name, f, info.Size())
}

func (s *Store) LastSize(game string) (int64, error) {
	entries, err := s.List(game)
	if err != nil || len(entries) == 0 {
		return 0, err
	}
	return s.stateSize(game, entries[0].ID)
}

func (s *Store) stateSize(game, id string) (int64, error) {
	info, err := s.root.Lstat("checkpoints/" + game + "/" + id + ".state")
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func (s *Store) CheckLoad(game, id string) error {
	if !validGame(game) || !validID.MatchString(id) {
		return ErrInvalid
	}
	copySize, err := s.stateSize(game, id)
	if err != nil {
		return err
	}
	return s.checkCopy(game, copySize)
}

func (s *Store) checkCopy(game string, copySize int64) error {
	last, err := s.LastSize(game)
	if err != nil {
		return err
	}
	return s.CheckSpace(last + copySize)
}

func (s *Store) CheckSpace(bytes int64) error {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(s.profile, &stat); err != nil {
		return err
	}
	available := uint64(stat.Bavail) * uint64(stat.Bsize)
	if available < s.Reserve || available-s.Reserve < uint64(bytes) {
		return ErrSpace
	}
	return nil
}
