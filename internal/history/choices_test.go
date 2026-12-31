package history

import (
	"os"
	"slices"
	"testing"
)

func TestDeviceChoices(t *testing.T) {
	dir := privateDir(t)
	a, b, c := testID(1), testID(2), testID(3)
	if err := Choose(dir, "one", []string{b, a}, false); err != nil {
		t.Fatal(err)
	}
	path, err := location(dir, "one")
	if err != nil {
		t.Fatal(err)
	}
	path += ".choices"
	info, err := os.Stat(path)
	if err != nil || info.Mode() != 0600 {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != `["`+b+`"]`+"\n" {
		t.Fatal(string(data))
	}
	ids := []string{c, b}
	if Choice(dir, "one", ids) != b || Choice(dir, "two", ids) != "" || Choice(dir, "one", []string{a}) != "" {
		t.Fatal("group changed")
	}
	if Choose(dir, "two", ids, false) != nil || Choose(dir, "one", ids, true) != nil || Choice(dir, "two", ids) != c || Choice(dir, "one", ids) != "" {
		t.Fatal("device isolation")
	}
	if os.WriteFile(path, []byte("{"), 0600) != nil || Choice(dir, "one", ids) != "" || Choose(dir, "one", ids, false) != nil || Choice(dir, "one", ids) != c {
		t.Fatal("damaged choice")
	}
	if os.Chmod(path, 0644) != nil || Choice(dir, "one", ids) != "" || Choose(dir, "one", ids, false) == nil {
		t.Fatal("unsafe choice")
	}
}

func TestChoiceLimitAndLinks(t *testing.T) {
	dir := privateDir(t)
	ids := make([]string, choiceLimit)
	for i := range ids {
		ids[i] = testID(i)
	}
	path, _, err := choices(dir, "one")
	if err != nil || publish(path, ids) != nil {
		t.Fatal("seed")
	}
	id := testID(choiceLimit)
	if Choose(dir, "one", []string{id}, false) != nil {
		t.Fatal("choose")
	}
	_, got, err := choices(dir, "one")
	if err != nil || !slices.Equal(got, append([]string{id}, ids[:choiceLimit-1]...)) {
		t.Fatal("order")
	}
	if Choose(dir, "one", []string{ids[1], id, ids[0]}, false) != nil || Choice(dir, "one", []string{id, ids[0]}) != "" {
		t.Fatal("old group choices")
	}
	if os.Link(path, path+".link") != nil || Choice(dir, "one", ids) != "" {
		t.Fatal("linked choices")
	}
	recent, _ := location(dir, "one")
	if recordAt(dir, "one", id, "", 123) != nil || os.Link(recent, recent+".link") != nil {
		t.Fatal("recent")
	}
	if got, err := Recent(dir, "one"); err != nil || !slices.Equal(got, []string{id}) {
		t.Fatal(got, err)
	}
}
