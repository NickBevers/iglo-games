package trialhost

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/savefile"
	"github.com/NickBevers/iglo-games/internal/trial"
	"github.com/NickBevers/iglo-games/internal/tv"
)

const labBase = "/var/lib/iglo-proof"
const wolfImage = "ghcr.io/games-on-whales/wolf:stable@sha256:b0ef253739f9bd49b71eba7e150c955fd05990c0d409e666d89236995351551a"

var seedName = regexp.MustCompile("^[0-9a-f]{32}$")
var objectID = regexp.MustCompile("^[0-9a-f]{64}$")

type factory struct {
	seed   trial.Run
	wolf   trial.Wolf
	direct bool
	device string
}

func trusted(path string, private bool, directory bool) bool {
	st, err := os.Lstat(path)
	if err != nil || st.Sys().(*syscall.Stat_t).Uid != 0 || st.Mode().Perm()&0022 != 0 || private && st.Mode().Perm()&0077 != 0 {
		return false
	}
	if directory {
		return st.IsDir()
	}
	return st.Mode().IsRegular()
}

// NewLab requires a pristine root owned seed and a dedicated private
// profile. No game runs in the seed itself. The lab operator must keep
// the old lab server offline while this dedicated host owns its ports.
func NewLab(ctx context.Context, device string, c *tv.Catalog, seed trial.Run, wolf trial.Wolf) (*Supervisor, error) {
	return newHost(ctx, device, c, seed, wolf, false)
}

func NewDirect(ctx context.Context, device string, c *tv.Catalog, seed trial.Run, wolf trial.Wolf) (*Supervisor, error) {
	return newHost(ctx, device, c, seed, wolf, true)
}

func newHost(ctx context.Context, device string, c *tv.Catalog, seed trial.Run, wolf trial.Wolf, direct bool) (*Supervisor, error) {
	base, hostname, ledger, history := labBase, "iglo-wolf-lab", "", ""
	if direct {
		base, hostname, ledger = directBase, "gaming", directBase+"/requests"
		history = directBase + "/history"
		if !trusted(history, true, true) || seed.Library != "/data/games" || !trusted(ledger, true, true) || !filterOK(ctx) {
			return nil, runner.ErrHost
		}
	} else if seed.Library != "/srv/iglo-lab" && seed.Library != "/srv/iglo-synthetic-"+filepath.Base(seed.RunDir) {
		return nil, runner.ErrHost
	}
	host, err := os.Hostname()
	root := seed.RunDir
	parent := root + "/state/" + strconv.FormatUint(seed.ClientID, 10)
	if err != nil || host != hostname || runtime.GOOS != "linux" || os.Geteuid() != 0 ||
		c == nil || device == "" || seed.ClientID == 0 || seed.UID != 1000 ||
		root != base+"/"+filepath.Base(root) || !seedName.MatchString(filepath.Base(root)) ||
		seed.Profile != parent+"/Iglo game session" || wolf.DockerSocket != "/var/run/docker.sock" ||
		!trusted(base, true, true) || !trusted(root, true, true) || !trusted(root+"/state", true, true) ||
		!trusted(root+"/state/cfg", true, true) || !trusted(parent, true, true) || !trusted(root+"/cores", false, true) {
		return nil, runner.ErrHost
	}
	if _, err := os.Lstat(root + "/claim"); !os.IsNotExist(err) {
		return nil, runner.ErrHost
	}
	f := factory{seed, wolf, direct, device}
	s, err := NewSupervisor(ctx, device, seed, c.Selection, f.provision)
	if err != nil {
		return nil, runner.ErrHost
	}
	s.historyDir, s.ledger = history, ledger
	return s, nil
}

// NewSupervisor binds a trusted catalog and lease provider to one profile.
func NewSupervisor(ctx context.Context, device string, seed trial.Run,
	selectGame func(string) (runner.Game, error),
	provision func(context.Context, runner.Game, bool) (*trial.Lease, func(context.Context) error, error),
) (*Supervisor, error) {
	if err := savefile.Recover(seed.Profile); err != nil {
		return nil, err
	}
	return &Supervisor{profileUID: seed.UID, library: seed.Library, profile: seed.Profile, cores: seed.RunDir + "/cores", ctx: ctx, device: device, selectGame: selectGame, used: map[string]bool{},
		provision: func(ctx context.Context, game runner.Game, auto bool) (generation, error) {
			l, run, err := provision(ctx, game, auto)
			if err != nil {
				return generation{}, err
			}
			return generation{l, run}, nil
		}}, nil
}

// The trusted Wolf configuration is provisioned offline. Replace only
// the previous generation identifiers. No request values enter TOML.
func render(input, seed, run string) (string, error) {
	prev, next := filepath.Base(seed), filepath.Base(run)
	if !seedName.MatchString(prev) || !seedName.MatchString(next) || prev == next ||
		strings.Count(input, "iglo_gba_"+prev) != 1 || strings.Count(input, seed+"/claim:/run/iglo-claim:ro") != 1 {
		return "", runner.ErrHost
	}
	updated := strings.ReplaceAll(input, seed+"/", run+"/")
	return strings.Replace(updated, "iglo_gba_"+prev, "iglo_gba_"+next, 1), nil
}

func validProfile(path string, uid uint32) bool {
	st, err := os.Lstat(path)
	return err == nil && st.IsDir() && st.Sys().(*syscall.Stat_t).Uid == uid && st.Mode().Perm()&0022 == 0
}

func (f factory) stage(run string, fds bool) (trial.Run, error) {
	r := f.seed
	r.Runtime = append([]trial.Bind(nil), r.Runtime...)
	seed := r.RunDir
	fail := func() (trial.Run, error) { return trial.Run{}, runner.ErrHost }
	if !validProfile(r.Profile, r.UID) || os.Mkdir(run, 0700) != nil || os.Mkdir(run+"/wolf", 0700) != nil || os.Mkdir(run+"/cfg", 0700) != nil || os.Mkdir(run+"/cores", 0755) != nil || os.Chmod(run+"/cores", 0755) != nil {
		return fail()
	}
	// The runner sees only read only hard links to the fixed trusted files.
	if f.direct && os.Mkdir(run+"/runtime", 0700) != nil {
		return fail()
	}
	for _, name := range []string{"iglo-games-gba", "startup-app.sh", "run-gba", "retroarch.cfg", "cores/mgba_libretro.so", "cores/gambatte_libretro.so", "cores/mupen64plus_next_libretro.so", "cores/dolphin.sh"} {
		if name == "cores/dolphin.sh" && f.direct {
			continue
		}
		if !trusted(seed+"/"+name, false, false) || os.Link(seed+"/"+name, run+"/"+name) != nil {
			return fail()
		}
	}
	// Older seeds can omit SNES, NES, 3DS and DS cores. A launch that needs
	// a missing core returns core_missing. Every installed core must be trusted.
	optional := []string{runner.AzaharCore, runner.Snes9xCore, runner.FCEUmmCore}
	if f.direct {
		optional = append(optional, "melondsds_libretro.so", "retroarch")
	}
	for _, name := range optional {
		core := "/cores/" + name
		if _, err := os.Lstat(seed + core); !os.IsNotExist(err) &&
			(!trusted(seed+core, false, false) || os.Link(seed+core, run+core) != nil) {
			return fail()
		}
	}
	for _, name := range []string{"cert.pem", "key.pem", "config.toml"} {
		path := seed + "/state/cfg/" + name
		if !trusted(path, true, false) {
			return fail()
		}
		data, err := os.ReadFile(path)
		if err != nil || len(data) == 0 || len(data) > 1<<20 {
			return fail()
		}
		if name == "config.toml" {
			out, err := render(string(data), seed, run)
			if err != nil {
				return fail()
			}
			if fds {
				out, err = mountFDS(out, &r)
				if err != nil {
					return fail()
				}
			}
			data = []byte(out)
		}
		if os.WriteFile(run+"/cfg/"+name, data, 0600) != nil {
			return fail()
		}
	}
	r.RunDir = run
	for i, b := range r.Runtime {
		if b.Source == seed+"/cores" || b.Source == seed+"/retroarch.cfg" || f.direct && (b.Source == seed+"/runtime/pulse-socket" || b.Source == seed+"/runtime/wayland-1") {
			r.Runtime[i].Source = run + strings.TrimPrefix(b.Source, seed)
		}
	}
	return r, nil
}

// Docker Engine 26.1.5 on VM 109 and Wolf facb8e0, verified 2026-12-21.
// All arguments are fixed except trusted generation and state directories.
// Only Wolf gets the Docker socket. Its app remains offline.
func create(ctx context.Context, root, run string) (string, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/docker", "--host=unix:///var/run/docker.sock", "create", "--pull=never", "--name", "iglo_wolf_"+filepath.Base(run),
		"--network", "host", "--restart=no", "--cap-drop", "NET_RAW", "--device", "/dev/uinput", "--device", "/dev/uhid", "--device-cgroup-rule", "c 13:* rmw",
		"-v", root+"/state:/etc/wolf", "-v", run+"/cfg:/etc/wolf/cfg", "-v", "/run/iglo-wolf:/run/user/wolf", "-v", run+"/wolf:/var/run/wolf",
		"-v", "/var/run/docker.sock:/var/run/docker.sock", "-v", "/run/udev:/run/udev:ro", "-v", "/dev/input:/dev/input:ro",
		"-e", "WOLF_INTERNAL_IP=192.168.0.154", "-e", "PULSE_SERVER=/run/user/wolf/pulse-socket", "-e", "WOLF_SOCKET_PATH=/var/run/wolf/wolf.sock",
		"-e", "WOLF_RENDER_NODE=software", "-e", "LIBGL_ALWAYS_SOFTWARE=1", "-e", "WOLF_USE_ZERO_COPY=TRUE", "-e", "WOLF_STOP_CONTAINER_ON_EXIT=FALSE", wolfImage)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/root"}
	data, err := cmd.Output()
	id := strings.TrimSpace(string(data))
	if err != nil || !objectID.MatchString(id) {
		return "", runner.ErrHost
	}
	return id, nil
}

func (f factory) provision(ctx context.Context, game runner.Game, autoSave bool) (*trial.Lease, func(context.Context) error, error) {
	if autoSave && (!f.direct || game.CoreFile() == runner.AzaharCore || strings.HasPrefix(string(game), "roms/gc/")) {
		return nil, nil, runner.ErrCore
	}
	if !game.Valid(f.seed.Library) {
		return nil, nil, runner.ErrMissing
	}
	var nonce [16]byte
	rand.Read(nonce[:])
	r, err := f.stage(filepath.Dir(f.seed.RunDir)+"/"+hex.EncodeToString(nonce[:]), game.IsFDS())
	if err != nil {
		return nil, nil, err
	}
	r.AutoSave = autoSave
	l, err := trial.NewManagedLease(f.device, r)
	if err != nil {
		return nil, nil, err
	}
	opening, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	w := f.wolf
	start := create
	if f.direct {
		start = createDirect
	}
	w.ContainerID, err = start(opening, f.seed.RunDir, r.RunDir)
	if err != nil {
		l.Close()
		return nil, nil, err
	}
	if f.direct {
		l.Release = stopGame
		l.Cleanup = func(runnerID string) error { return reap(f.seed.RunDir, r.RunDir, w.ContainerID, runnerID) }
	}
	return l, func(ctx context.Context) error { return w.Supervise(ctx, l) }, nil
}

// canMountFDS looks before a session is reserved. A failure after that stops
// the supervisor for every console.
func canMountFDS(seed, library string) bool {
	data, err := os.ReadFile(seed + "/state/cfg/config.toml")
	if err != nil {
		return false
	}
	_, err = mountFDS(string(data), &trial.Run{Library: library})
	return err == nil
}

// Wolf facb8e0, lab/wolf-app.toml, checked 2027-01-01. The ROM bind
// excludes bios. Keep the extra read only bind in the exact inspection list.
func mountFDS(config string, r *trial.Run) (string, error) {
	bind := r.FDSBind()
	for _, b := range r.Runtime {
		if b.Destination == bind.Destination {
			if b != bind {
				return "", runner.ErrHost
			}
			return config, nil
		}
	}
	roms := r.Library + "/roms:/library/roms:ro"
	if strings.Count(config, roms) != 1 {
		return "", runner.ErrHost
	}

	for _, quote := range []string{`"`, "'"} {
		entry := quote + roms + quote
		if strings.Contains(config, entry) {
			bios := quote + bind.Source + ":" + bind.Destination + ":ro" + quote
			r.Runtime = append(r.Runtime, bind)
			return strings.Replace(config, entry, entry+", "+bios, 1), nil
		}
	}
	return "", runner.ErrHost
}
