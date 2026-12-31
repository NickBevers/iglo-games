# Iglo Games

Local draft. Go 1.25 or newer. The HTTPS server supports the TV catalog. The GBA launch model runs only in tests. A valid GBA launch on the server returns HTTP 503 with `{"error":"host_offline"}`. No emulator or Wolf calls are enabled.

## Run locally

Use a read only Games share with `roms` and optional `covers` folders. Put a TLS certificate that covers the listen host and its private key outside this directory. Give the TV its issuing CA. For the server, supply a private 0600 JSON file that maps device names to unique bearer strings. Generate each token from 32 random bytes with URL safe base64. Give each TV only its own token in a private file. Never pass token values on the command line.

```sh
go run ./cmd/iglo-games -library /data/games \
  -devices /run/iglo-games/devices.json \
  -cert /run/iglo-games/server.crt -key /run/iglo-games/server.key
```

The default address is 127.0.0.1:8443. Set `-listen` to an explicit address for a private test network. Restart to rotate credentials. Send SIGHUP to the service process to refresh the snapshot. A scan error preserves the previous snapshot. Restart after replacing the share mount.

Set `-library-index` to an absolute path to the optional [private index](scripts/library-index/README.md).
Use a regular file of at most 8 MiB. Symlinks and files writable by the group or others are refused.
The service reads the index at startup and on SIGHUP. It swaps the catalog and groups together.
A bad index logs one warning without names or paths. Missing metadata falls back to file names.

See [PLAN.md](PLAN.md) for routes. Pages contain up to 48 games. Repeat the same system and query with the returned cursor. An empty cursor ends paging. Restart the query on `invalid_cursor`. Queries accept up to 512 bytes. Request IDs accept 1 to 128 URL unreserved ASCII characters. Only populated systems appear. The first 5000 entries per system after exclusions are indexed. IDs follow the exact folder and file name. Moving or renaming a file changes its ID.

Put PNG, JPEG or WebP covers in `covers/<system>`. The server matches the full game name without the extension. It ignores case and extra spaces only for a unique match. It keeps region and edition tags. No external lookup runs.

Local images can be up to 10 MiB and 16 million pixels, with at most 16384 pixels per side. The server uses the BSD licensed `golang.org/x/image` package for WebP decoding and scaling. For images above 2 MiB or 8 million pixels it serves a PNG up to 640 pixels per side to stay within the TV limits. It leaves the original intact.

The test model holds one reservation for 30 seconds. A retry of an active request returns its launch. It rejects reused request IDs for five minutes after preparation. Cancellation never ends a running game. The model loses all state on restart. The host must reconcile live runners before accepting any requests. [WOLF.md](WOLF.md) covers the open requirements.

```sh
gofmt -l .
go test -race ./...
go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./...
```
