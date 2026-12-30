//go:build !linux

package overlay

import "os"

func buffer() (*os.File, error) {
	f, err := os.CreateTemp("", "iglo-menu-*")
	if err != nil {
		return nil, err
	}
	if err = os.Remove(f.Name()); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
