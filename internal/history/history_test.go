package history

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func testID(i int) string {
	h := sha256.Sum256([]byte(strconv.Itoa(i)))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

func privateDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestHistoryPerDeviceAndOrder(t *testing.T) {
	dir := privateDir(t)
	if ids, err := Recent(dir, "tv"); err != nil || len(ids) != 0 {
		t.Fatal("empty history", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("read created files")
	}
	for i := 1; i <= Limit+3; i++ {
		if err := recordAt(dir, "tv", testID(i), "", int64(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := recordAt(dir, "tv", testID(5), "", 99); err != nil {
		t.Fatal(err)
	}
	path, err := location(dir, "tv")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil || before.Mode() != 0600 {
		t.Fatal("history is not private")
	}
	if err := recordAt(dir, "tv", testID(5), "", 99); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("rewrote unchanged state")
	}
	want := []string{testID(5)}
	for i := Limit + 3; i > 3; i-- {
		if i != 5 {
			want = append(want, testID(i))
		}
	}
	ids, err := Recent(dir, "tv")
	if err != nil || !slices.Equal(ids, want) {
		t.Fatal("wrong history order or bound", err)
	}
	if ids, err := Recent(dir, "other"); err != nil || len(ids) != 0 {
		t.Fatal("mixed TV histories")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || strings.Contains(files[0].Name(), "tv") {
		t.Fatal("unexpected files")
	}
}

func TestHistoryOlderAndDuplicateEntries(t *testing.T) {
	dir := privateDir(t)
	path, _ := location(dir, "one")
	data, err := json.Marshal(state{1, []play{{testID(1), 5, ""}, {testID(2), 15, ""}, {"invalid", 30, ""}, {testID(1), 20, ""}, {testID(3), 0, ""}, {testID(4), 15, ""}}})
	if err != nil || os.WriteFile(path, data, 0600) != nil {
		t.Fatal("fixture")
	}
	ids, err := Recent(dir, "one")
	if err != nil || !slices.Equal(ids, []string{testID(1), testID(2), testID(4)}) {
		t.Fatal("wrong newest order")
	}
}

func TestHistoryPreservesUnknownOrCorruptFiles(t *testing.T) {
	dir := privateDir(t)
	path, _ := location(dir, "one")
	for _, body := range []string{"", "{", "null", `{"version":0,"games":[]}`, `{"version":2,"games":[]}`, strings.Repeat("x", maxBytes+1)} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Recent(dir, "one"); err == nil {
			t.Fatal("accepted unusable history")
		}
		if err := Record(dir, "one", testID(1), ""); err == nil {
			t.Fatal("overwrote unusable history")
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != body {
			t.Fatal("changed original state")
		}
	}
	if err := os.Chmod(dir, 0755); err != nil || Record(dir, "other", testID(1), "") == nil {
		t.Fatal("shared directory accepted")
	}
}

func TestHistoryRejectsUntrustedFiles(t *testing.T) {
	dir := privateDir(t)
	if Record(dir, "one", "roms/gc/game.rvz", "") == nil {
		t.Fatal("recorded path")
	}
	if err := Record(dir, "one", testID(1), ""); err != nil {
		t.Fatal(err)
	}
	path, _ := location(dir, "one")
	other, _ := location(dir, "other")
	if err := os.Symlink(path, other); err != nil {
		t.Fatal(err)
	}
	if _, err := Recent(dir, "other"); err == nil {
		t.Fatal("followed symlink")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Recent(dir, "one"); err == nil {
		t.Fatal("read shared state")
	}
}

func TestSaveHistory(t *testing.T) {
	dir := privateDir(t)
	id := testID(1)
	path, _ := location(dir, "tv")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check := func(device string, want ...string) {
		t.Helper()
		got, err := Recent(dir, device)
		if err != nil || !slices.Equal(got, want) {
			t.Fatal(got, err)
		}
	}
	must(Remove(dir, "tv", id, ""))
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("created history")
	}
	old := `{"version":1,"games":[{"game_id":"` + id + `","played_at":1}]}`
	must(os.WriteFile(path, []byte(old), 0600))
	check("tv", id)
	must(recordAt(dir, "tv", id, "event", 2))
	check("tv", id+":event", id)
	must(recordAt(dir, "tv", id, "", 2))
	check("tv", id, id+":event")
	must(Record(dir, "other", id, "event"))
	must(Remove(dir, "tv", id, "event"))
	check("tv", id)
	check("other", id+":event")
	before, err := os.Stat(path)
	must(err)
	must(Remove(dir, "tv", id, "event"))
	after, err := os.Stat(path)
	must(err)
	if !os.SameFile(before, after) {
		t.Fatal("rewrote unchanged list")
	}
	must(Remove(dir, "tv", id, ""))
	check("tv")
}

func TestInvalidSave(t *testing.T) {
	dir := privateDir(t)
	path, _ := location(dir, "tv")
	for _, bad := range []string{`"main"`, `null`, `1`, `{}`} {
		data := `{"version":1,"games":[{"game_id":"` + testID(1) + `","played_at":3,"save":` + bad + `},{"game_id":"` + testID(2) + `","played_at":2}]}`
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := Recent(dir, "tv"); err != nil || !slices.Equal(got, []string{testID(2)}) {
			t.Fatal(bad, got, err)
		}
	}
}

func TestConcurrentHistory(t *testing.T) {
	dir := privateDir(t)
	for i := range Limit {
		if err := Record(dir, "tv", testID(i), ""); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for i := range Limit {
		wg.Go(func() {
			if err := Remove(dir, "tv", testID(i), ""); err != nil {
				t.Error(err)
			}
			if err := Record(dir, "tv", testID(i), "event"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got, err := Recent(dir, "tv")
	if err != nil || len(got) != Limit {
		t.Fatal(got, err)
	}
	for i := range Limit {
		if !slices.Contains(got, testID(i)+":event") {
			t.Fatal("missing event", i)
		}
	}
}
