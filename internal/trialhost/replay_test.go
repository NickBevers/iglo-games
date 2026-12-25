package trialhost

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
)

func replayDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRememberReopensPrivateLedger(t *testing.T) {
	dir := replayDir(t)
	const device, request = "test-tv", "private-request"
	if err := remember(dir, device, request); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatal("missing durable marker")
	}
	info, err := entries[0].Info()
	if err != nil || !replayName.MatchString(info.Name()) || info.Mode() != 0600 || info.Size() != 0 || strings.Contains(info.Name(), device) || strings.Contains(info.Name(), request) {
		t.Fatal("wrong replay marker")
	}
	if err := remember(dir, device, request); err != runner.ErrBusy {
		t.Fatal("replayed request", err)
	}
	if err := remember(dir, "other-tv", request); err != nil {
		t.Fatal("unrelated device blocked", err)
	}
}

func TestRememberCapacityAndExpiry(t *testing.T) {
	dir := replayDir(t)
	now := time.Now().Truncate(time.Second)
	add := func(id string) error { return rememberAt(dir, "tv", id, now, 2) }
	if add("a") != nil {
		t.Fatal("first admission")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal("first marker")
	}
	first := filepath.Join(dir, files[0].Name())
	if add("b") != nil || add("c") != runner.ErrBusy {
		t.Fatal("capacity check failed")
	}
	// Clock rollback must never shorten the replay window.
	if rememberAt(dir, "tv", "a", now.Add(-time.Hour), 2) != runner.ErrBusy {
		t.Fatal("rollback accepted a replay")
	}
	cutoff := now.Add(-7 * 24 * time.Hour)
	if err := os.Chtimes(first, cutoff, cutoff.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if add("c") != runner.ErrBusy {
		t.Fatal("evicted unexpired marker")
	}
	if err := os.Chtimes(first, cutoff, cutoff); err != nil {
		t.Fatal(err)
	}
	if add("c") != nil {
		t.Fatal("expired marker blocked new admission")
	}
	if _, err := os.Lstat(first); !os.IsNotExist(err) {
		t.Fatal("stale marker retained")
	}
	if remember(dir, "tv", "b") != runner.ErrBusy || remember(dir, "tv", "a") != nil {
		t.Fatal("wrong replay window")
	}
}

func TestRememberRejectsUnsafeState(t *testing.T) {
	dir := replayDir(t)
	alias := dir + "/alias"
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", dir + "/missing", alias, dir + "/."} {
		if remember(path, "tv", "one") != runner.ErrHost {
			t.Fatal("unsafe ledger accepted")
		}
	}
	if os.Chmod(dir, 0755) != nil || remember(dir, "tv", "one") != runner.ErrHost {
		t.Fatal("shared directory accepted")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	unrelated := dir + "/" + strings.Repeat("a", 64)
	old := time.Now().Add(-30 * 24 * time.Hour)
	if os.WriteFile(unrelated, nil, 0600) != nil || os.Chtimes(unrelated, old, old) != nil {
		t.Fatal("unrelated file")
	}
	if remember(dir, "tv", "one") != nil {
		t.Fatal("unrelated file blocked ledger")
	}
	bad := dir + "/iglo-request-v1-" + strings.Repeat("b", 64)
	if os.Symlink(unrelated, bad) != nil || remember(dir, "tv", "two") != runner.ErrHost {
		t.Fatal("linked replay marker accepted")
	}
	if _, err := os.Stat(bad); err != nil {
		t.Fatal("unexpected cleanup", err)
	}
}

func TestOnlyOneConcurrentAdmission(t *testing.T) {
	dir := replayDir(t)
	var admitted atomic.Int32
	var group sync.WaitGroup
	for range 24 {
		group.Go(func() {
			switch err := remember(dir, "tv", "same"); err {
			case nil:
				admitted.Add(1)
			case runner.ErrBusy:
			default:
				t.Error(err)
			}
		})
	}
	group.Wait()
	if admitted.Load() != 1 {
		t.Fatal("expected one admission", admitted.Load())
	}
}
