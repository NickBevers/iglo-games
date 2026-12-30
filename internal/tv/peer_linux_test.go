//go:build linux && (amd64 || arm64)

package tv

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/trial"
)

const probeGame runner.Game = "roms/gb/Example game.gb"

// This subprocess runs only inside the isolated test container.
func TestClaimReceiver(t *testing.T) {
	if os.Getenv("IGLO_CLAIM_RECEIVER") != "1" {
		t.Skip("container only")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	selected, err := trial.ReceiveGame(ctx, "/run/iglo-claim/launch.sock", "/library")
	if err != nil || selected != probeGame {
		t.Fatal("incorrect selection")
	}
}

// Use a static test binary on the disposable VM. No Wolf session or TV is
// necessary. This verifies catalog selection through the real socket and Docker.
func TestLabDockerVerifier(t *testing.T) {
	if os.Getenv("IGLO_TEST_LAB_DOCKER") != "1" {
		t.Skip("requires disposable VM")
	}
	host, err := os.Hostname()
	if err != nil || host != "iglo-wolf-lab" || os.Getuid() != 0 {
		t.Fatal("expected disposable host")
	}
	const image = "ghcr.io/games-on-whales/es-de:edge@sha256:b718b0a0782a98c6f4a761bc43b2ac984d732f3e2f647ee4614c4986db6b194d"
	const inspectSocket = "/var/run/docker.sock"
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	docker := func(args ...string) string {
		cmd := exec.CommandContext(ctx, "docker", append([]string{"--host=unix://" + inspectSocket}, args...)...)
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	dir, err := os.MkdirTemp("/var/lib", "iglo-identity-test.")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	seed := make([]byte, 16)
	rand.Read(seed)
	generation := hex.EncodeToString(seed)
	r := trial.Run{ClientID: 12345, UID: 1000, RunDir: dir + "/" + generation, Library: dir + "/library", Profile: dir + "/profile", ImageID: docker("image", "inspect", "--format", "{{.Id}}", image)}
	for _, d := range []string{r.RunDir, r.Profile, r.Library + "/roms/gb"} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(r.RunDir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{r.Library + "/" + string(probeGame), r.RunDir + "/startup-app.sh", r.RunDir + "/run-gba"} {
		if err := os.WriteFile(f, []byte("fixture"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.RunDir+"/iglo-games-gba", data, 0755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{r.Library + "/roms", r.Library + "/roms/gb", r.RunDir + "/iglo-games-gba"} {
		if err := os.Chmod(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
	lease, err := trial.NewLease("tv1", r)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	lib, err := os.OpenRoot(r.Library)
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	catalog, err := Scan(lib)
	if err != nil || len(catalog.games) != 1 {
		t.Fatal("scan failed")
	}
	service, err := NewTrial(catalog, map[string]string{"tv1": tv1}, lease)
	if err != nil {
		t.Fatal(err)
	}
	response := call(service, "POST", "/launches", tv1, fmt.Sprintf(`{"game_id":"%s","request_id":"first"}`, catalog.games[0].ID))
	var prepared launch
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &prepared) != nil {
		t.Fatal("request denied")
	}
	id, _, err := lease.Wait(ctx)
	if id != prepared.ID {
		t.Fatal("reservation mismatch")
	}
	if err != nil {
		t.Fatal(err)
	}
	cid := docker("create", "--pull=never", "--network=none", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--read-only", "--user=1000:1000", "--name=iglo_gba_"+generation+"_12345",
		"-e", "IGLO_CLAIM_RECEIVER=1",
		"-v", r.RunDir+"/iglo-games-gba:/opt/iglo/iglo-games-gba:ro",
		"-v", r.RunDir+"/startup-app.sh:/opt/gow/startup-app.sh:ro",
		"-v", r.RunDir+"/run-gba:/opt/iglo/run-gba:ro",
		"-v", r.RunDir+"/claim:/run/iglo-claim:ro",
		"-v", r.Library+"/roms:/library/roms:ro",
		"-v", r.Profile+":/home/retro:rw",
		"--entrypoint=/opt/iglo/iglo-games-gba", image, "-test.run=^TestClaimReceiver$")
	if _, err := hex.DecodeString(cid); err != nil || len(cid) != 64 {
		t.Fatal("unexpected id")
	}
	defer func() {
		if err := exec.Command("docker", "--host=unix://"+inspectSocket, "rm", "-f", cid).Run(); err != nil {
			t.Error(err)
		}
	}()
	docker("start", cid)
	if err := lease.Serve(ctx, id, trial.Created{Generation: generation, ContainerID: cid, ClientID: r.ClientID}, inspectSocket); err != nil {
		t.Log("state", docker("inspect", "--format", "{{.State.Status}} {{range .Mounts}}{{.Destination}} {{end}}", cid))
		t.Fatal("identity rejected")
	}
	if docker("wait", cid) != "0" || !lease.RunnerExited(ctx, inspectSocket) {
		t.Fatal("unconfirmed exit")
	}
	if _, err := lease.Prepare("tv1", "next", probeGame); err != runner.ErrBusy {
		t.Fatal("spent lease admitted")
	}
	if _, err := os.Stat(filepath.Join(r.Profile, ".iglo-games.lock")); !os.IsNotExist(err) {
		t.Fatal("unexpected profile state")
	}
}
