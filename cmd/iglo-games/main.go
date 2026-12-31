package main

import (
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/NickBevers/iglo-games/internal/broker"
	"github.com/NickBevers/iglo-games/internal/tv"
)

func service(c *tv.Catalog, tokens map[string]string, socket string) (*tv.Service, error) {
	if socket == "" {
		return tv.New(c, tokens)
	}
	client, err := broker.NewClient(socket)
	if err != nil {
		return nil, err
	}
	return tv.NewBrokered(c, tokens, client)
}

func main() {
	var launch launchOptions
	flag.StringVar(&launch.address, "listen", "127.0.0.1:8443", "HTTPS address")
	flag.StringVar(&launch.library, "library", "", "Games share")
	index := flag.String("library-index", "", "absolute path to the private library index")
	creds := flag.String("devices", "", "private JSON file of TV tokens")
	cert := flag.String("cert", "", "TLS certificate")
	key := flag.String("key", "", "TLS private key")
	flag.StringVar(&launch.lab, "lab-broker-socket", "", "absolute Unix socket path on iglo-wolf-lab to enable trial launches")
	flag.StringVar(&launch.direct, "direct-broker-socket", "", "enable the Pi catalog on gaming with "+directSocket)
	flag.Parse()
	if launch.library == "" || *creds == "" || *cert == "" || *key == "" {
		flag.Usage()
		os.Exit(2)
	}
	host, _ := os.Hostname()
	socket, err := launch.socket(host, os.Geteuid())
	if err != nil {
		log.Fatal(err)
	}
	root, err := os.OpenRoot(launch.library)
	if err != nil {
		log.Fatal("cannot open library")
	}
	defer root.Close()
	c, err := tv.ScanWithIndex(root, *index)
	if err != nil {
		log.Fatal("cannot scan library")
	}
	info, err := os.Lstat(*creds)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 1<<20 {
		log.Fatal("expected a private 0600 credentials file")
	}
	data, err := os.ReadFile(*creds)
	var tokens map[string]string
	if err != nil || json.Unmarshal(data, &tokens) != nil {
		log.Fatal("cannot read credentials")
	}
	handler, err := service(c, tokens, socket)
	if err != nil {
		log.Fatal(err)
	}
	reload := make(chan os.Signal, 1)
	signal.Notify(reload, syscall.SIGHUP)
	go func() {
		for range reload {
			next, err := tv.ScanWithIndex(root, *index)
			if err != nil {
				log.Print("cannot refresh library")
				continue
			}
			handler.Replace(next)
		}
	}()
	server := http.Server{Addr: launch.address, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	if err := launch.serve(&server, *cert, *key); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal("cannot serve HTTPS")
	}
}
