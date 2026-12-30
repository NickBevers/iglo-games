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
	before, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	flags := os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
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
	current, err := root.OpenRoot(".")
	if err != nil {
		return nil, err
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
	// A link shares permissions. Never chmod a profile supplied inode.
	if info.Mode() == 0600 {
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
	return publish(dir, name, f, info.Size())
}
