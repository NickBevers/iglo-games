package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
)

var testStem = strings.TrimSuffix(filepath.Base(string(game)), ".GBA")
var testSlot = "/saves/sorted/core/" + testStem + ".state"

func TestMain(m *testing.M) {
	if mode := os.Getenv("IGLO_RUNNER_FAKE"); mode != "" {
		if os.Args[1] == "--features" {
			fmt.Println("Features:\nIglo checkpoint stdin v1")
			return
		}
		fakeRetroArch(mode)
		return
	}
	os.Exit(m.Run())
}

func fakeRetroArch(mode string) {
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGTERM)
	go func() { <-quit; os.Exit(0) }()
	must := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	var commands *os.File
	if mode == "3ds" {
		settings, err := os.ReadFile(os.Args[len(os.Args)-1])
		must(err)
		if !strings.Contains(string(settings), `stdin_cmd_enable = "true"`) {
			panic("stdin disabled")
		}
		commands, err = os.Create("commands")
		must(err)
		defer commands.Close()
	}
	tree := "saves"
	if mode == "event" {
		settings, err := os.ReadFile(os.Args[len(os.Args)-1])
		must(err)
		for _, key := range []string{"savefile_directory", "savestate_directory"} {
			if !strings.Contains(string(settings), key+" = \""+os.Getenv("HOME")+"/event-saves\"") {
				panic("missing event directory")
			}
		}
		tree = "event-saves"
	}
	slot := "." + strings.Replace(testSlot, "/saves/", "/"+tree+"/", 1)
	must(os.MkdirAll(filepath.Dir(slot), 0700))
	fmt.Print(strings.Repeat("noise", 100000))
	scanner := bufio.NewScanner(os.Stdin)
	saves := 0
	if mode == "boot" {
		saves = 10
	}
	isPaused := false
	for scanner.Scan() {
		if commands != nil {
			_, err := fmt.Fprintln(commands, scanner.Text())
			must(err)
		}
		fmt.Print("noise")
		switch scanner.Text() {
		case "GET_STATUS":
			if mode == "boot" {
				fmt.Print("GET_STATUS CONTENTLESS")
				mode = "play"
			} else if isPaused {
				fmt.Println("GET_STATUS PAUSED GBA")
			} else {
				fmt.Println("GET_STATUS PLAYING GBA")
			}
		case "PAUSE_TOGGLE":
			isPaused = !isPaused
		case "IGLO_CHECKPOINT_SAVE 1":
			saves++
			switch mode {
			case "exit":
				return
			case "silent":
				continue
			}
			publish := func(path string) {
				must(os.WriteFile(path+".pending", []byte(fmt.Sprint(saves)), 0600))
				must(os.Rename(path+".pending", path))
			}
			if mode == "two" {
				// Make both candidates visible in the same directory rename.
				must(os.MkdirAll("pending/core", 0700))
				name := filepath.Base(slot) + suffix
				publish("pending/" + name)
				publish("pending/core/" + name)
				must(os.Rename("pending", "saves/pair"))
			} else {
				publish(slot + suffix)
			}
		case "LOAD_STATE_SLOT 1000":
			fmt.Print("LOAD_STATE_")
			time.Sleep(time.Millisecond)
			if mode == "event" {
				tree = "event-saves/mGBA"
			}
			battery := tree + "/" + testStem + ".srm"
			must(os.WriteFile(battery, nil, 0600))
			fmt.Print("SLOT 1000")
			time.Sleep(10 * time.Millisecond)
			state, err := os.ReadFile(slot + "1000")
			must(err)
			must(os.WriteFile(battery, state, 0600))
		default:
			panic(scanner.Text())
		}
	}
}

func fakeConfig(t *testing.T, mode string) Config {
	c := fixture(t)
	t.Setenv("IGLO_RUNNER_FAKE", mode)
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	bin, err := os.Executable()
	check(t, err)
	c.CheckpointRetroArch = bin
	c.AutoSave = true
	c.timing = sessionTiming{time.Minute, 600 * time.Millisecond, time.Second, time.Millisecond}
	return c
}

func startSession(t *testing.T, c Config) (*Session, func()) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	started := make(chan *Session, 1)
	c.OnSession = func(s *Session) { started <- s }
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx, game) }()
	select {
	case s := <-started:
		stop := func() { cancel(); check(t, <-done) }
		return s, stop
	case err := <-done:
		t.Fatalf("early exit %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	return nil, nil
}

func wantBytes(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	check(t, err)
	if string(got) != want {
		t.Fatalf("%s got %q want %q", path, got, want)
	}
}

func TestSessionLoad(t *testing.T) {
	for _, mode := range []string{"play", "event"} {
		t.Run(mode, func(t *testing.T) { testSessionLoad(t, mode) })
	}
}

func testSessionLoad(t *testing.T, mode string) {
	c := fakeConfig(t, mode)
	main := c.Profile + "/saves/" + testStem + ".srm"
	if mode == "event" {
		c.Save = "event"
		check(t, os.WriteFile(main, []byte("main"), 0600))
	}
	slot := c.Profile + strings.Replace(testSlot, "/saves/", "/"+c.saveTree()+"/", 1)
	check(t, os.MkdirAll(filepath.Dir(slot), 0700))
	check(t, os.WriteFile(slot, []byte("original"), 0600))
	check(t, os.WriteFile(slot+"999", []byte("player"), 0600))
	srm := c.Profile + "/" + c.saveTree() + "/" + testStem + ".srm"
	if mode == "event" {
		srm = c.Profile + "/event-saves/mGBA/" + testStem + ".srm"
		check(t, os.MkdirAll(filepath.Dir(srm), 0700))
	}
	check(t, os.WriteFile(srm, []byte("battery"), 0600))
	s, stop := startSession(t, c)
	ctx := t.Context()
	e, err := s.Save(ctx, "First")
	check(t, err)
	if e.Kind != checkpoint.Manual || e.Name != "First" || e.Core != s.core {
		t.Fatal(e)
	}
	if mode == "event" {
		source, err := os.Stat(slot + suffix)
		check(t, err)
		saved, err := os.Stat(c.Profile + "/checkpoints/" + s.game + "/" + e.ID + ".state")
		check(t, err)
		if os.SameFile(source, saved) {
			t.Fatal("linked checkpoint")
		}
	}
	for range 6 {
		check(t, s.Load(ctx, e.ID))
		// The fake acknowledges the command before writing battery memory.
		_, err = s.SetPaused(ctx, false)
		check(t, err)
		wantBytes(t, slot+"1000", "1")
		wantBytes(t, slot, "original")
	}
	list, err := s.store.List(s.game)
	check(t, err)
	if len(list) != 7 || list[0].Kind != checkpoint.Undo {
		t.Fatal(list)
	}
	dir := c.Profile + "/checkpoints/" + s.game + "/"
	wantBytes(t, dir+list[0].ID+".state", "7")
	stop()
	wantBytes(t, slot+"999", "player")
	wantBytes(t, slot, "original")
	wantBytes(t, srm, "1")
	if mode == "event" {
		wantBytes(t, main, "main")
	}
	files, err := filepath.Glob(dir + "backups/*.srm")
	check(t, err)
	if len(files) != 2 {
		t.Fatal(files)
	}
	wantBytes(t, files[0], "battery")
	wantBytes(t, files[1], "1")
	if _, err := s.Save(ctx, ""); !errors.Is(err, ErrNoSession) {
		t.Fatal(err)
	}
}

func TestSessionBoot(t *testing.T) {
	c := fakeConfig(t, "play")
	s, stop := startSession(t, c)
	e, err := s.Save(t.Context(), "")
	check(t, err)
	stop()
	t.Setenv("IGLO_RUNNER_FAKE", "boot")
	c.Checkpoint = e.ID
	s, stop = startSession(t, c)
	_, err = s.SetPaused(t.Context(), true)
	check(t, err)
	slot := c.Profile + testSlot + "1000"
	wantBytes(t, slot, "1")
	list, err := s.store.List(s.game)
	check(t, err)
	if len(list) != 1 {
		t.Fatal(list)
	}
	stop()
	if _, err := os.Stat(slot); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}

	missing := c
	missing.CheckpointRetroArch += ".missing"
	if err := missing.Run(t.Context(), game); !errors.Is(err, ErrCore) {
		t.Fatal(err)
	}
	check(t, os.WriteFile(c.Core, []byte("other"), 0600))
	if err := c.Run(t.Context(), game); !errors.Is(err, checkpoint.ErrCore) {
		t.Fatal(err)
	}
	check(t, os.Remove(c.Profile+"/checkpoints/"+s.game+"/"+e.ID+".state"))
	if err := c.Run(t.Context(), game); !errors.Is(err, checkpoint.ErrMissing) {
		t.Fatal(err)
	}
}

func TestSessionPublishFailures(t *testing.T) {
	for mode, want := range map[string]error{"silent": context.DeadlineExceeded, "exit": ErrNoSession, "two": checkpoint.ErrInvalid} {
		t.Run(mode, func(t *testing.T) {
			c := fakeConfig(t, mode)
			s, stop := startSession(t, c)
			_, err := s.Save(t.Context(), "")
			if !errors.Is(err, want) {
				t.Fatalf("got %v want %v", err, want)
			}
			stop()
		})
	}
}

func TestSessionTicks(t *testing.T) {
	c := fakeConfig(t, "play")
	c.timing.interval = 50 * time.Millisecond
	s, stop := startSession(t, c)
	defer stop()
	pause := func(want bool) {
		got, err := s.SetPaused(t.Context(), want)
		check(t, err)
		if got != want {
			t.Fatal(got)
		}
	}
	count := func() int {
		list, err := s.store.List(s.game)
		check(t, err)
		return len(list)
	}
	pause(true)
	pause(true)
	initial := count()
	time.Sleep(140 * time.Millisecond)
	if count() != initial {
		t.Fatal("tick saved while paused")
	}
	pause(false)
	for range 4 {
		_, err := s.Save(t.Context(), "")
		check(t, err)
	}
	deadline := time.Now().Add(time.Second)
	for count() <= initial+4 {
		if time.Now().After(deadline) {
			t.Fatal("no tick")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSessionLoadOldestUndo(t *testing.T) {
	c := fakeConfig(t, "play")
	s, stop := startSession(t, c)
	defer stop()
	source := "saves/previous"
	check(t, os.WriteFile(c.Profile+"/"+source, []byte("previous"), 0600))
	now := time.Now().UTC().Truncate(time.Hour)
	var oldest string
	for i := range 10 {
		e, err := s.store.Add(s.game, source, checkpoint.Undo, "", s.core, now.Add(time.Duration(i)))
		check(t, err)
		if i == 0 {
			oldest = e.ID
		}
	}
	check(t, s.Load(t.Context(), oldest))
	wantBytes(t, c.Profile+testSlot+"1000", "previous")
	if _, err := s.store.Get(s.game, oldest, s.core); !errors.Is(err, checkpoint.ErrMissing) {
		t.Fatal(err)
	}
}

func TestSessionRefusedLoad(t *testing.T) {
	c := fakeConfig(t, "play")
	s, stop := startSession(t, c)
	defer stop()
	// Both refusals can finish before the fake installs its SIGTERM handler.
	_, err := s.SetPaused(t.Context(), false)
	check(t, err)
	source := "saves/other"
	check(t, os.WriteFile(c.Profile+"/"+source, []byte("other"), 0600))
	e, err := s.store.Add(s.game, source, checkpoint.Manual, "", strings.Repeat("0", 64), time.Now())
	check(t, err)
	if err := s.Load(t.Context(), e.ID); !errors.Is(err, checkpoint.ErrCore) {
		t.Fatal(err)
	}
	check(t, os.Remove(c.Profile+"/checkpoints/"+s.game+"/"+e.ID+".state"))
	if err := s.Load(t.Context(), e.ID); !errors.Is(err, checkpoint.ErrMissing) {
		t.Fatal(err)
	}
	if regular(c.Profile + testSlot + suffix) {
		t.Fatal("saved before checking entry")
	}
}

func TestBrokenStoreFallback(t *testing.T) {
	for _, profile := range []bool{false, true} {
		c := fakeConfig(t, "play")
		check(t, os.WriteFile(c.RetroArch, []byte("#!/bin/sh\necho stock > used\n"), 0700))
		if profile {
			link := t.TempDir() + "/profile"
			check(t, os.Symlink(c.Profile, link))
			c.Profile = link
		} else {
			check(t, os.Symlink(t.TempDir(), c.Profile+"/checkpoints"))
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		check(t, c.Run(ctx, game))
		wantBytes(t, c.Profile+"/used", "stock\n")
		c.Checkpoint = "missing"
		if c.Run(t.Context(), game) == nil {
			t.Fatal("boot accepted")
		}
	}
}

func TestBatteryCandidates(t *testing.T) {
	for _, local := range []bool{false, true} {
		c := fakeConfig(t, "play")
		s, stop := startSession(t, c)
		entry, err := s.Save(t.Context(), "")
		check(t, err)
		for i := range 7 {
			dir := fmt.Sprintf("%s/saves/%d", c.Profile, i)
			check(t, os.MkdirAll(dir, 0700))
			check(t, os.WriteFile(dir+"/"+testStem+".srm", []byte(fmt.Sprint(i)), 0600))
		}
		want := 7
		if local {
			want = 1
			check(t, os.WriteFile(filepath.Dir(c.Profile+testSlot)+"/"+testStem+".srm", []byte("local"), 0600))
		}
		check(t, s.Load(t.Context(), entry.ID))
		stop()
		files, err := filepath.Glob(c.Profile + "/checkpoints/*/backups/*.srm")
		check(t, err)
		if len(files) != want {
			t.Fatal(files)
		}
		if local {
			wantBytes(t, files[0], "local")
		}
	}
}

func TestBatteryUnsettled(t *testing.T) {
	c := fakeConfig(t, "play")
	path := c.Profile + "/saves/" + testStem + ".srm"
	check(t, os.WriteFile(path, []byte("original"), 0600))
	s, stop := startSession(t, c)
	defer stop()
	e, err := s.Save(t.Context(), "")
	check(t, err)
	check(t, s.Load(t.Context(), e.ID))
	_, err = s.SetPaused(t.Context(), true)
	check(t, err)
	check(t, os.Truncate(path, 0))
	check(t, s.Load(t.Context(), e.ID))
	_, err = s.SetPaused(t.Context(), true)
	check(t, err)
	check(t, os.Truncate(path, 0))
	go func() { time.Sleep(10 * time.Millisecond); os.WriteFile(path, []byte("complete"), 0600) }()
	check(t, s.Load(t.Context(), e.ID))
	files, err := filepath.Glob(c.Profile + "/checkpoints/*/backups/*.srm")
	check(t, err)
	if len(files) != 2 {
		t.Fatal(files)
	}
	wantBytes(t, files[1], "complete")
}

func TestRunnerKilledDuringSession(t *testing.T) {
	if raw := os.Getenv("IGLO_CRASH_CONFIG"); raw != "" {
		var c Config
		check(t, json.Unmarshal([]byte(raw), &c))
		c.AutoSave = true
		t.Setenv("IGLO_RUNNER_FAKE", "play")
		c.OnSession = func(s *Session) {
			e, err := s.Save(t.Context(), "first")
			check(t, err)
			check(t, s.Load(t.Context(), e.ID))
			_, err = s.SetPaused(t.Context(), true)
			check(t, err)
			check(t, syscall.Kill(os.Getpid(), syscall.SIGKILL))
		}
		check(t, c.Run(t.Context(), game))
		return
	}
	c := fakeConfig(t, "play")
	slot := c.Profile + testSlot
	check(t, os.MkdirAll(filepath.Dir(slot), 0700))
	check(t, os.WriteFile(slot, []byte("player"), 0600))
	battery := c.Profile + "/saves/" + testStem + ".srm"
	check(t, os.WriteFile(battery, []byte("original"), 0600))
	raw, err := json.Marshal(map[string]string{"Profile": c.Profile, "Core": c.Core, "Library": c.Library, "RetroArch": c.RetroArch, "CheckpointRetroArch": c.CheckpointRetroArch})
	check(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.CheckpointRetroArch, "-test.run=^TestRunnerKilledDuringSession$")
	cmd.Env = append(os.Environ(), "IGLO_RUNNER_FAKE=", "IGLO_CRASH_CONFIG="+string(raw))
	out, err := cmd.CombinedOutput()
	if err == nil || ctx.Err() != nil || cmd.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("%v %s", err, out)
	}
	// The emulator inherits the lock until it sees EOF on stdin.
	lock, err := os.Open(c.Profile + "/.iglo-games.lock")
	check(t, err)
	defer lock.Close()
	for {
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err != syscall.EWOULDBLOCK {
			check(t, err)
			break
		}
		check(t, delay(ctx, 10*time.Millisecond))
	}
	check(t, syscall.Flock(int(lock.Fd()), syscall.LOCK_UN))
	wantBytes(t, slot, "player")
	wantBytes(t, battery, "1")
	wantBytes(t, slot+"1000", "1")
	s, stop := startSession(t, c)
	list, err := s.store.List(s.game)
	check(t, err)
	if len(list) != 2 {
		t.Fatal(list)
	}
	check(t, s.Load(ctx, list[0].ID))
	wantBytes(t, slot+"1000", "2")
	stop()
	wantBytes(t, slot, "player")
	if _, err := os.Stat(slot + "1000"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	dir := c.Profile + "/checkpoints/" + s.game + "/"
	files, err := filepath.Glob(dir + "backups/*.srm")
	check(t, err)
	if len(files) < 1 {
		t.Fatal(files)
	}
	wantBytes(t, files[0], "original")
	for i, e := range list {
		wantBytes(t, dir+e.ID+".state", fmt.Sprint(2-i))
	}
}

func TestSessionSpace(t *testing.T) {
	c := fakeConfig(t, "play")
	s, stop := startSession(t, c)
	defer stop()
	e, err := s.Save(t.Context(), "")
	check(t, err)
	_, err = operate(s, t.Context(), time.Second, func(ctx context.Context) (bool, error) {
		s.store.Reserve = ^uint64(0)
		return false, s.tick()
	})
	if err != checkpoint.ErrSpace {
		t.Errorf("tick %v", err)
	}
	if _, err := s.Save(t.Context(), ""); err != checkpoint.ErrSpace {
		t.Errorf("manual %v", err)
	}
	if err := s.Load(t.Context(), e.ID); err != checkpoint.ErrSpace {
		t.Errorf("load %v", err)
	}
	if _, err := s.SetPaused(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	wantBytes(t, c.Profile+testSlot+suffix, "1")
}

func TestRefuseLoadWithoutUndo(t *testing.T) {
	c := fakeConfig(t, "play")
	s, stop := startSession(t, c)
	defer stop()
	ctx := t.Context()
	e, err := s.Save(ctx, "")
	check(t, err)
	check(t, s.Load(ctx, e.ID))
	_, err = s.SetPaused(ctx, false)
	check(t, err)
	battery := c.Profile + "/saves/" + testStem + ".srm"
	check(t, os.WriteFile(battery, []byte("current"), 0600))
	// An invalid staging file prevents publication of the next undo.
	path := c.Profile + testSlot + suffix
	check(t, os.Remove(path))
	check(t, os.Symlink(battery, path))
	if err := s.Load(ctx, e.ID); err != checkpoint.ErrInvalid {
		t.Fatal(err)
	}
	_, err = s.SetPaused(ctx, false)
	check(t, err)
	wantBytes(t, battery, "current")
}

func TestUndoWhilePaused(t *testing.T) {
	c := fakeConfig(t, "play")
	s, stop := startSession(t, c)
	defer stop()
	ctx := t.Context()
	e, err := s.Save(ctx, "")
	check(t, err)
	for _, pause := range []bool{true, true, false, true, true} {
		_, err = s.SetPaused(ctx, pause)
		check(t, err)
		if !pause {
			continue
		}
		check(t, s.Load(ctx, e.ID))
	}
	list, err := s.store.List(s.game)
	check(t, err)
	if len(list) != 3 || list[0].Kind != checkpoint.Undo || list[1].Kind != checkpoint.Undo {
		t.Fatal(list)
	}
}

func TestNoLoadPreservesSlots(t *testing.T) {
	c := fakeConfig(t, "play")
	s, stop := startSession(t, c)
	_, err := s.Save(t.Context(), "")
	check(t, err)
	slot := c.Profile + testSlot
	for _, n := range []string{"999", "1000"} {
		check(t, os.WriteFile(slot+n, []byte(n), 0600))
	}
	stop()
	for _, n := range []string{"999", "1000"} {
		wantBytes(t, slot+n, n)
	}
}

func TestEmptyFirstBattery(t *testing.T) {
	c := fakeConfig(t, "play")
	s, stop := startSession(t, c)
	defer stop()
	e, err := s.Save(t.Context(), "")
	check(t, err)
	check(t, os.WriteFile(c.Profile+"/saves/"+testStem+".srm", nil, 0600))
	check(t, s.Load(t.Context(), e.ID))
	files, err := os.ReadDir(c.Profile + "/checkpoints/" + s.game + "/backups")
	check(t, err)
	if len(files) != 0 {
		t.Fatal(files)
	}
}

func TestBatteryRetention(t *testing.T) {
	c := fakeConfig(t, "play")
	s, stop := startSession(t, c)
	defer stop()
	e, err := s.Save(t.Context(), "")
	check(t, err)
	path := c.Profile + "/saves/" + testStem + ".srm"
	for i := range 14 {
		check(t, os.WriteFile(path, []byte(fmt.Sprint(i+10)), 0600))
		check(t, s.Load(t.Context(), e.ID))
		_, err = s.SetPaused(t.Context(), true)
		check(t, err)
	}
	files, err := filepath.Glob(c.Profile + "/checkpoints/*/backups/*.srm")
	check(t, err)
	if len(files) != 11 {
		t.Fatal(len(files))
	}
	wantBytes(t, files[0], "10")
	wantBytes(t, files[1], "14")
}

func TestFirstBatteryCopies(t *testing.T) {
	c := fakeConfig(t, "play")
	s, err := c.newSession(Game(game), c.Core)
	check(t, err)
	defer s.close()
	dir := "checkpoints/" + s.game + "/backups"
	check(t, s.root.MkdirAll(dir, 0700))
	path := "saves/live.srm"
	for i := range 52 {
		s.firstBattery = false
		check(t, s.root.WriteFile(path, []byte(fmt.Sprint(i)), 0600))
		check(t, s.backup(t.Context(), dir, path))
	}
	files, err := os.ReadDir(c.Profile + "/" + dir)
	check(t, err)
	if len(files) != 50 {
		t.Fatal(len(files))
	}
	wantBytes(t, c.Profile+"/"+dir+"/"+files[0].Name(), "2")
	check(t, s.root.WriteFile(path, []byte("new"), 0600))
	check(t, s.backup(t.Context(), dir, path))
	s.firstBattery = false
	check(t, s.backup(t.Context(), dir, path))
	files, err = os.ReadDir(c.Profile + "/" + dir)
	check(t, err)
	if len(files) != 50 || !strings.HasSuffix(files[49].Name(), firstSuffix) {
		t.Fatal(files)
	}
	wantBytes(t, c.Profile+"/"+dir+"/"+files[49].Name(), "new")
}

func TestReservedCleanupFailure(t *testing.T) {
	c := fakeConfig(t, "play")
	s, stop := startSession(t, c)
	e, err := s.Save(t.Context(), "")
	check(t, err)
	check(t, s.Load(t.Context(), e.ID))
	_, err = s.SetPaused(t.Context(), true)
	check(t, err)
	path := c.Profile + testSlot + "1000"
	check(t, os.Remove(path))
	check(t, os.Mkdir(path, 0700))
	check(t, os.WriteFile(path+"/keep", nil, 0600))
	stop()
}

func TestMenuAndTVPause(t *testing.T) {
	for _, mode := range []string{"play", "event"} {
		t.Run(mode, func(t *testing.T) {
			c := fakeConfig(t, mode)
			if mode == "event" {
				c.Save = mode
				check(t, os.MkdirAll(c.Profile+"/event-saves/mGBA", 0700))
				check(t, os.WriteFile(c.Profile+"/event-saves/mGBA/"+testStem+".srm", []byte("battery"), 0600))
			}
			opened := make(chan context.Context, 1)
			c.Menu = func(ctx context.Context, _ *Session, _ context.CancelFunc) { opened <- ctx }
			s, stop := startSession(t, c)
			defer stop()
			menu := <-opened
			tv := t.Context()
			pause := func(ctx context.Context, on, want bool) {
				t.Helper()
				got, err := s.SetPaused(ctx, on)
				check(t, err)
				if got != want {
					t.Fatal(got)
				}
			}
			pause(menu, true, true)
			e, err := s.Save(menu, "test")
			check(t, err)
			pause(tv, true, true)
			check(t, s.Load(tv, e.ID))
			pause(menu, false, true)
			pause(menu, true, true)
			pause(tv, false, true)
			pause(tv, true, true)
			check(t, s.Load(menu, e.ID))
			entries, err := s.List(menu)
			check(t, err)
			if len(entries) != 2 || entries[0].Kind != checkpoint.Undo || entries[1].ID != e.ID {
				t.Fatal(entries)
			}
			check(t, s.Resume(menu))
			pause(menu, false, false)
			pause(tv, true, true)
			pause(menu, true, true)
			check(t, s.Resume(menu))
			pause(menu, false, false)
		})
	}
}

func TestMenuPanic(t *testing.T) {
	c := fakeConfig(t, "play")
	started := make(chan struct{})
	c.Menu = func(ctx context.Context, s *Session, _ context.CancelFunc) {
		if _, err := s.SetPaused(ctx, true); err != nil {
			t.Error(err)
		}
		close(started)
		panic("menu")
	}
	s, stop := startSession(t, c)
	defer stop()
	<-started
	for {
		got, err := s.SetPaused(t.Context(), false)
		check(t, err)
		if !got && s.life.Err() == nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
}

func TestAzaharMenu(t *testing.T) {
	c := fakeConfig(t, "3ds")
	c.Cores = filepath.Dir(c.Core)
	const rom Game = "roms/3ds/Fog Flower.3ds"
	addGame(t, c, rom)
	check(t, os.WriteFile(c.Cores+"/"+AzaharCore, nil, 0600))
	c.timing.interval = time.Millisecond
	c.OnSession = func(*Session) { t.Error("3DS session reached the TV") }
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opened := make(chan struct{})
	c.Menu = func(menu context.Context, s *Session, stop context.CancelFunc) {
		defer stop()
		if s.HasCheckpoints() || s.store != nil || s.root != nil {
			t.Error("opened checkpoint store")
		}
		_, save := s.Save(menu, "test")
		_, list := s.List(menu)
		for _, err := range []error{save, list, s.Load(menu, "test"), s.tick(), s.boot("test")} {
			if err != ErrNoSession {
				t.Errorf("checkpoint call returned %v", err)
			}
		}
		if paused, err := s.SetPaused(menu, true); !paused || err != nil {
			t.Errorf("pause %v %v", paused, err)
		}
		if err := s.Resume(menu); err != nil {
			t.Error(err)
		}
		close(opened)
	}
	check(t, c.RunGame(ctx, rom))
	check(t, ctx.Err())
	select {
	case <-opened:
	default:
		t.Fatal("menu did not finish")
	}
	wantBytes(t, c.Profile+"/commands", strings.Repeat("GET_STATUS\nPAUSE_TOGGLE\nGET_STATUS\n", 2))
	for _, dir := range []string{"checkpoints", "states"} {
		if _, err := os.Stat(filepath.Join(c.Profile, dir)); !os.IsNotExist(err) {
			t.Fatalf("unexpected %s directory: %v", dir, err)
		}
	}
}

func TestCheckpointOverrides(t *testing.T) {
	got := Config{AutoSave: true}.retroArchOverrides("roms/gba/Breeze.gba")
	for _, line := range []string{`stdin_cmd_enable = "true"`, `config_save_on_exit = "false"`, `savestate_auto_save = "false"`, `savestate_auto_load = "false"`} {
		if strings.Count(got, line+"\n") != 1 {
			t.Errorf("%s in %s", line, got)
		}
	}
}

func TestAzaharMenuFallback(t *testing.T) {
	for _, probe := range []string{"echo old", "exit 1"} {
		t.Run(probe, func(t *testing.T) {
			c := libraryFixture(t)
			const rom Game = "roms/3ds/Fog Flower.3ds"
			addGame(t, c, rom)
			check(t, os.WriteFile(c.Cores+"/"+AzaharCore, nil, 0600))
			script := `#!/bin/sh
if [ "$1" = "--features" ]; then
    ` + probe + `
    exit 0
fi
cp "$7" override
`
			check(t, os.WriteFile(c.RetroArch, []byte(script), 0700))
			c.Menu = func(context.Context, *Session, context.CancelFunc) { t.Error("unexpected menu") }
			check(t, c.RunGame(t.Context(), rom))
			data, err := os.ReadFile(c.Profile + "/override")
			check(t, err)
			if strings.Contains(string(data), "stdin_cmd_enable") {
				t.Fatal("enabled stdin")
			}
		})
	}
}
