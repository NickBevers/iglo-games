package trialhost

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/NickBevers/iglo-games/internal/runner"
)

func TestDirectIsolation(t *testing.T) {
	seed, run := directBase+"/"+strings.Repeat("a", 32), directBase+"/"+strings.Repeat("b", 32)
	args := strings.Join(directArgs(seed, run), " ")
	for _, part := range []string{"WOLF_HTTP_PORT=48989", "WOLF_HTTPS_PORT=48984", "WOLF_RTSP_SETUP_PORT=49010", "WOLF_CONTROL_PORT=48999", "WOLF_VIDEO_PING_PORT=49100", "WOLF_AUDIO_PING_PORT=49200", "/mnt/dev/input:/dev/input:ro", "/mnt/udev:/run/udev:ro", run + "/runtime:/run/user/wolf", seed + "/state:/etc/wolf", wolfImage} {
		if !strings.Contains(args, part) {
			t.Fatalf("missing %s", part)
		}
	}
	for _, part := range []string{"--privileged", "--cap-add", "/dev:/dev", " /dev/input:/dev/input:ro", " /run/udev:/run/udev:ro", "/etc/wolf:/etc/wolf", "47989", "SOFTWARE", "/srv/iglo-lab"} {
		if strings.Contains(args, part) {
			t.Fatalf("unexpected %s", part)
		}
	}
	wolf, game := strings.Repeat("1", 64), strings.Repeat("2", 64)
	if len(cleanupArgs(seed, run, wolf, game)) != 5 || len(cleanupArgs(seed, run, wolf, "")) != 4 {
		t.Fatal("valid cleanup rejected")
	}
	for _, bad := range [][4]string{{seed, seed, wolf, game}, {seed, seed + "/../" + strings.Repeat("b", 32), wolf, game}, {seed, run, "-f", game}, {seed, run, wolf, wolf}, {seed, run, wolf, "abc"}} {
		if cleanupArgs(bad[0], bad[1], bad[2], bad[3]) != nil {
			t.Fatal("unsafe cleanup accepted")
		}
	}
}

func TestDirectRestart(t *testing.T) {
	dir := t.TempDir()
	if os.Chmod(dir, 0700) != nil {
		t.Fatal("chmod")
	}
	newHost := func() *Supervisor {
		return &Supervisor{ctx: t.Context(), device: "tv", ledger: dir,
			selectGame: func(string) (runner.Game, error) { return "roms/gb/game.gb", nil },
			provision: func(context.Context, runner.Game, bool) (generation, error) {
				return generation{new(fakeLease), func(context.Context) error { return nil }}, nil
			}}
	}
	s := newHost()
	if _, err := s.Prepare(t.Context(), "tv", "foo", "one", false); err != nil || s.Wait() != nil {
		t.Fatal("failed first admission")
	}
	s = newHost()
	if _, err := s.Prepare(t.Context(), "tv", "foo", "two", false); err != runner.ErrBusy {
		t.Fatal("replayed across restart")
	}
	if _, err := s.Prepare(t.Context(), "tv", "bar", "two", false); err != nil || s.Wait() != nil {
		t.Fatal("new admission blocked")
	}
}
