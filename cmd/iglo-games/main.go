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

	"github.com/NickBevers/iglo-games/internal/tv"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:8443", "HTTPS address")
	share := flag.String("library", "", "Games share")
	creds := flag.String("devices", "", "private JSON file of TV tokens")
	cert := flag.String("cert", "", "TLS certificate")
	key := flag.String("key", "", "TLS private key")
	flag.Parse()
	if *share == "" || *creds == "" || *cert == "" || *key == "" {
		flag.Usage()
		os.Exit(2)
	}
	root, err := os.OpenRoot(*share)
	if err != nil {
		log.Fatal("cannot open library")
	}
	defer root.Close()
	c, err := tv.Scan(root)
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
	handler, err := tv.New(c, tokens)
	if err != nil {
		log.Fatal(err)
	}
	reload := make(chan os.Signal, 1)
	signal.Notify(reload, syscall.SIGHUP)
	go func() {
		for range reload {
			next, err := tv.Scan(root)
			if err != nil {
				log.Print("cannot refresh library")
				continue
			}
			handler.Replace(next)
		}
	}()
	server := http.Server{Addr: *addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	if err := server.ListenAndServeTLS(*cert, *key); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal("cannot serve HTTPS")
	}
}
