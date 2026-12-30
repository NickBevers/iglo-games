package trialhost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
)

const directBase = "/var/lib/iglo-direct"

// Compare the active guest firewall to the rules verified at installation.
// The catalog checks the peer IP independently before the TLS handshake.
func filterOK(ctx context.Context) bool {
	ctx, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	path := directBase + "/filter.sha256"
	if !trusted(path, true, false) {
		return false
	}
	expected, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	cmd := exec.CommandContext(ctx, "/usr/sbin/nft", "--numeric", "--stateless", "list", "table", "inet", "iglo_direct")
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	b, err := cmd.Output()
	sum := sha256.Sum256(b)
	return err == nil && len(b) > 0 && hex.EncodeToString(sum[:]) == strings.TrimSpace(string(expected))
}

// Wolf facb8e0 state/data-structures.hpp and Docker 29.10.2 on gaming,
// 2026-12-21. Keep the legacy host, input sockets and profile separate.
func directArgs(root, run string) []string {
	return []string{"--host=unix:///var/run/docker.sock", "create", "--pull=never", "--name", "iglo_wolf_" + filepath.Base(run),
		"--network", "host", "--restart=no", "--cap-drop", "NET_RAW", "--device", "/dev/uinput", "--device", "/dev/uhid", "--device-cgroup-rule", "c 13:* rmw",
		"--device", "/dev/dri/card1", "--device", "/dev/dri/renderD128",
		"-v", root + "/state:/etc/wolf", "-v", run + "/cfg:/etc/wolf/cfg", "-v", run + "/runtime:/run/user/wolf", "-v", run + "/wolf:/var/run/wolf",
		"-v", "/var/run/docker.sock:/var/run/docker.sock", "-v", "/mnt/udev:/run/udev:ro", "-v", "/mnt/dev/input:/dev/input:ro",
		"-e", "WOLF_INTERNAL_IP=192.168.0.221", "-e", "WOLF_SOCKET_PATH=/var/run/wolf/wolf.sock", "-e", "WOLF_RENDER_NODE=/dev/dri/renderD128",
		"-e", "WOLF_USE_ZERO_COPY=TRUE", "-e", "WOLF_STOP_CONTAINER_ON_EXIT=FALSE",
		"-e", "WOLF_HTTP_PORT=48989", "-e", "WOLF_HTTPS_PORT=48984", "-e", "WOLF_RTSP_SETUP_PORT=49010", "-e", "WOLF_CONTROL_PORT=48999", "-e", "WOLF_VIDEO_PING_PORT=49100", "-e", "WOLF_AUDIO_PING_PORT=49200", wolfImage}
}

func createDirect(ctx context.Context, root, run string) (string, error) {
	if !filterOK(ctx) {
		return "", runner.ErrHost
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/docker", directArgs(root, run)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/root"}
	data, err := cmd.Output()
	id := strings.TrimSpace(string(data))
	if err != nil || !objectID.MatchString(id) {
		return "", runner.ErrHost
	}
	return id, nil
}

func cleanupArgs(seed, run, wolf, game string) []string {
	if seed == run || !objectID.MatchString(wolf) || game == wolf {
		return nil
	}
	for _, p := range []string{seed, run} {
		if !seedName.MatchString(filepath.Base(p)) || p != directBase+"/"+filepath.Base(p) {
			return nil
		}
	}
	args := []string{"--host=unix:///var/run/docker.sock", "rm", "-v", wolf}
	if game != "" {
		if !objectID.MatchString(game) {
			return nil
		}
		args = append(args, game)
	}
	return args
}

// Called under the admission lock only after verified teardown. Docker
// refuses removal if a stopped container was restarted in the meantime.
func reap(seed, run, wolf, game string) error {
	args := cleanupArgs(seed, run, wolf, game)
	if args == nil || !trusted(run, true, true) {
		return runner.ErrHost
	}
	ctx, stop := context.WithTimeout(context.Background(), 15*time.Second)
	defer stop()
	cmd := exec.CommandContext(ctx, "/usr/bin/docker", args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/root"}
	if cmd.Run() != nil || os.RemoveAll(run) != nil {
		return runner.ErrHost
	}
	return nil
}
