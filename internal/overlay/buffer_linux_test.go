package overlay

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestMemfd(t *testing.T) {
	f, err := buffer()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	path, err := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", f.Fd()))
	if err != nil || !strings.Contains(path, "memfd:iglo-menu") {
		t.Fatal(path, err)
	}
}
