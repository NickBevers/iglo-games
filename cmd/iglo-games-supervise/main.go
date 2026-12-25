// Command iglo-games-supervise runs one operator selected catalog game on
// a dedicated Linux host. It has no network listener or public control API.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/NickBevers/iglo-games/internal/broker"
	"github.com/NickBevers/iglo-games/internal/runner"
	"github.com/NickBevers/iglo-games/internal/trial"
	"github.com/NickBevers/iglo-games/internal/trialhost"
	"github.com/NickBevers/iglo-games/internal/tv"
)

type deviceList []trialhost.Device

func (list *deviceList) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode((*[]trialhost.Device)(list)) != nil || len(*list) == 0 {
		return runner.ErrHost
	}
	return nil
}

type config struct {
	Devices deviceList
	Device  string
	Run     trial.Run
	Wolf    trial.Wolf
}

func readConfig(path string) (config, error) {
	var cfg config
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return cfg, runner.ErrHost
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 65536 {
		return cfg, runner.ErrHost
	}
	file, err := os.Open(path)
	if err != nil {
		return cfg, runner.ErrHost
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil || !os.SameFile(info, st) || st.Sys().(*syscall.Stat_t).Uid != 0 {
		return cfg, runner.ErrHost
	}
	decoder := json.NewDecoder(io.LimitReader(file, 65537))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&cfg) != nil || decoder.Decode(new(any)) != io.EOF {
		return config{}, runner.ErrHost
	}
	return cfg, nil
}

func run(ctx context.Context, path, id, socket string, uid uint, direct bool) error {
	expected, create := "iglo-wolf-lab", trialhost.NewLab
	if direct {
		if path != "/var/lib/iglo-direct/config.json" || socket != "/run/iglo-direct/broker.sock" || id != "" {
			return runner.ErrHost
		}
		expected, create = "gaming", trialhost.NewDirect
	}
	host, err := os.Hostname()
	if err != nil || host != expected || runtime.GOOS != "linux" || os.Getuid() != 0 {
		return runner.ErrHost
	}
	cfg, err := readConfig(path)
	if err != nil {
		return err
	}
	library, err := os.OpenRoot(cfg.Run.Library)
	if err != nil {
		return runner.ErrHost
	}
	defer library.Close()
	catalog, err := tv.Scan(library)
	if err != nil {
		return runner.ErrHost
	}
	if socket != "" {
		if uid == 0 || uid >= uint(^uint32(0)) || uint32(uid) == cfg.Run.UID {
			return runner.ErrHost
		}
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		host, err := create(ctx, cfg.Device, catalog, cfg.Run, cfg.Wolf, cfg.Devices...)
		if err != nil {
			return err
		}
		listener, err := broker.Listen(socket, uint32(uid), host)
		if err != nil {
			return err
		}
		fmt.Println("Local broker listening.")
		err = listener.Serve(ctx)
		stop()
		if host.Wait() != nil {
			return runner.ErrHost
		}
		return err
	}
	game, err := catalog.Selection(id)
	if err != nil {
		return err
	}
	runs, err := trialhost.DeviceRuns(cfg.Device, cfg.Run, cfg.Devices)
	if err != nil {
		return err
	}
	l, err := trial.NewManagedLease(cfg.Device, runs[cfg.Device])
	if err != nil {
		return err
	}
	defer l.Close()
	reservation, err := l.Prepare(cfg.Device, rand.Text(), game)
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cfg.Wolf.Supervise(ctx, l) }()
	if l.Ready(ctx, reservation) {
		fmt.Println("Ready for one launch of Iglo game session.")
	}
	return <-done
}

func main() {
	path := flag.String("config", "", "absolute path of root owned 0600 lab configuration")
	id := flag.String("game-id", "", "opaque ID from this lab catalog")
	socket := flag.String("lab-broker-socket", "", "private lab Unix socket for the catalog")
	direct := flag.String("direct-broker-socket", "", "dedicated Pi catalog socket on gaming")
	uid := flag.Uint("catalog-uid", 0, "dedicated nonroot catalog user ID")
	flag.Parse()
	if *direct != "" {
		if *socket != "" {
			flag.Usage()
			os.Exit(2)
		}
		*socket = *direct
	}
	if *path == "" || (*id == "") == (*socket == "") || (*socket == "") != (*uid == 0) || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, *path, *id, *socket, *uid, *direct != "")
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Could not confirm a complete trial. Reconcile the host before retrying.")
		os.Exit(1)
	}
	if *socket == "" {
		fmt.Println("Confirmed game and Wolf exit.")
	}
}
