package library

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
)

const sample = `{"version":1,"systems":{"gba":{"files":{"Pebble.gba":{"g":"group","t":"Sky Pebble","c":"puzzle","l":"USA","n":["Rock"]}}}}}`

func TestIndex(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/index.json"
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(sample)
	if idx, err := readIndex(path); err != nil || idx["gba"].Files["Pebble.gba"].Names[0] != "Rock" {
		t.Fatal("valid index refused")
	}
	if err := os.Symlink(path, path+".link"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"relative", dir, path + ".link", path + ".absent"} {
		if _, err := readIndex(name); err == nil {
			t.Error("unsafe path")
		}
	}
	for _, mode := range []os.FileMode{0620, 0602, 0666, 0600, 0644} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := readIndex(path); (err == nil) != (mode&0022 == 0) {
			t.Error(mode)
		}
	}
	for _, bad := range []string{sample + "{}", sample[:20], `{"version":1}`, `{"version":1,"systems":{"gba":{}}}`} {
		write(bad)
		if _, err := readIndex(path); err == nil {
			t.Error("bad shape")
		}
	}
	for _, pair := range [][2]string{{"version", "unknown"}, {"version", "Version"}, {`"version":1`, `"version":2,"version":1`}, {`"Rock"`, "null"}, {`"l":"USA"`, `"l":"bad\n","l":"USA"`}, {"1", "2"}, {"puzzle", "all"}, {"puzzle", "unknown"}, {"Pebble.gba", "../bad"}, {"Pebble.gba", `a\\b`}, {"USA", "\xff"}, {"USA", `\ud800`}} {
		write(strings.Replace(sample, pair[0], pair[1], 1))
		if _, err := readIndex(path); err == nil {
			t.Error(pair)
		}
	}
	for _, field := range []string{"Pebble.gba", "group", "Sky Pebble", "USA", "Rock"} {
		limit := 512
		if field == "Pebble.gba" {
			limit = 255
		}
		for _, value := range []string{"", " ", `bad\n`, `\u007f`, `a\u202eb`, strings.Repeat("x", limit+1), strings.Repeat("x", limit)} {
			write(strings.Replace(sample, field, value, 1))
			if _, err := readIndex(path); (err == nil) != (len(value) == limit) {
				t.Error(field, len(value))
			}
		}
	}
	write(sample + strings.Repeat(" ", maxSize-len(sample)))
	if _, err := readIndex(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, maxSize+1); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&buf)
	if Load("") != nil || Load(path) != nil || strings.Count(buf.String(), "\n") != 1 || strings.Contains(buf.String(), "index.json") || strings.Contains(buf.String(), "Pebble") {
		t.Fatal("unsafe fallback")
	}
}

func TestUnknownConsole(t *testing.T) {
	var buf bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&buf)
	data := strings.Replace(sample, `"systems":{`, `"systems":{"future":{"files":{}},"alpha":{"files":{}},`, 1)
	idx, err := parseIndex([]byte(data))
	if err != nil || len(idx) != 1 || idx["gba"].Files["Pebble.gba"].Category != "puzzle" {
		t.Fatal(idx, err)
	}
	if strings.Count(buf.String(), "\n") != 1 || !strings.HasSuffix(buf.String(), "Count 2, first \"alpha\"\n") {
		t.Fatal(idx, err, buf.String())
	}
	for _, system := range []string{"snes", "nes", "fds", "3ds"} {
		if idx, err := parseIndex([]byte(strings.Replace(sample, `"gba"`, `"`+system+`"`, 1))); err != nil || len(idx[system].Files) != 1 {
			t.Fatal(system, err)
		}
	}
	if _, err := parseIndex([]byte(strings.Replace(data, `"files":{}`, `"files":{"bad":{}}`, 1))); err == nil {
		t.Fatal("accepted damaged section")
	}
}
