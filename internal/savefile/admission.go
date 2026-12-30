package savefile

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"syscall"

	"github.com/NickBevers/iglo-games/internal/history"
)

func validProfile(profile string) bool {
	return filepath.IsAbs(profile) && profile == filepath.Clean(profile) && profile != "/"
}

// Preview never creates a marker. The caller must recheck the snapshot.
func Preview(profile string, work func() error) error {
	if !validProfile(profile) {
		return ErrUnsupported
	}
	if _, err := os.Lstat(profile + ".admission"); !errors.Is(err, os.ErrNotExist) {
		return ErrBusy
	}
	return work()
}

func Guard(profile string, work func() error) error { return admission(profile, work, false) }
func Recover(profile string) error                  { return admission(profile, nil, true) }

// The trusted parent is outside the container. A session creates a directory.
// An edit atomically links its locked file at the same admission path.
func admission(profile string, work func() error, recovering bool) error {
	if !validProfile(profile) {
		return ErrUnsupported
	}
	path, lock := profile+".admission", profile+".edit"
	if recovering {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return nil
		}
	}
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	own, err := f.Stat()
	if err != nil || own.Mode() != 0600 || int(own.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return ErrUnsupported
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return ErrBusy
	}
	if !recovering {
		if err := os.Link(lock, path); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	// A marker linked to the lock we hold belongs to us or a dead edit.
	current, e := os.Lstat(path)
	if e != nil || !os.SameFile(own, current) {
		return ErrBusy
	}
	if heal(profile) != nil {
		log.Print("Event save cleanup failed")
	}
	if !recovering {
		err = work()
	}
	current, e = os.Lstat(path)
	if e != nil || !os.SameFile(own, current) {
		return ErrChanged
	}
	if e = os.Remove(path); e != nil {
		return e
	}
	return err
}

var temporary = regexp.MustCompile(`^\.iglo-(gift|undo|metadata|backup)-[A-Z2-7]{26}$`)

func names(d *os.Root) ([]string, error) {
	f, err := d.Open(".")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Readdirnames(-1)
}

func cleanTemps(d *os.Root) error {
	defer d.Close()
	files, err := names(d)
	if err != nil {
		return err
	}
	dirty := false
	for _, name := range files {
		if !temporary.MatchString(name) {
			continue
		}
		info, e := d.Lstat(name)
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if err = d.Remove(name); err != nil {
			return err
		}
		dirty = true
	}
	if dirty {
		return syncDir(d)
	}
	return nil
}

func heal(profile string) error {
	s := Store{Profile: profile}
	root, err := os.OpenRoot(filepath.Dir(profile))
	if err != nil {
		return err
	}
	defer root.Close()
	p, err := s.child(root, filepath.Base(profile), nil)
	if err != nil {
		return err
	}
	defer p.Close()
	owner, err := p.Stat(".")
	if err != nil {
		return err
	}
	for _, tree := range []string{"event-saves", "save-backups"} {
		if _, err = p.Lstat(tree); errors.Is(err, os.ErrNotExist) {
			continue
		}
		d, e := s.child(p, tree, owner)
		if e != nil {
			return e
		}
		defer d.Close()
		games, e := names(d)
		if e != nil {
			return e
		}
		for _, game := range games {
			if tree == "event-saves" && game != "nds" && game != "mGBA" {
				continue
			}
			info, e := d.Lstat(game)
			if e != nil || !info.IsDir() {
				continue
			}
			var repair os.FileInfo
			if tree == "event-saves" || history.ValidID(game) {
				repair = owner
			}
			sub, e := s.child(d, game, repair)
			if e != nil {
				return e
			}
			if e = cleanTemps(sub); e != nil {
				return e
			}
		}
	}
	return nil
}
