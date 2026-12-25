# Iglo Games

Go 1.25 or newer. The HTTPS catalog serves the TV and phone. By default, a valid launch returns HTTP 503 with `{"error":"host_offline"}`. Launches need a configured broker.

## Run locally

Use a read only Games share with `roms` and optional `covers` folders. Put a TLS certificate that covers the listen host and its private key outside this directory. Give the TV its issuing CA. For the server, supply a private 0600 JSON file that maps device names to unique bearer strings. Generate each token from 32 random bytes with URL safe base64. Give each device only its own token in a private file. Never pass token values on the command line.

```sh
go run ./cmd/iglo-games -library /data/games \
  -devices /run/iglo-games/devices.json \
  -cert /run/iglo-games/server.crt -key /run/iglo-games/server.key
```

The default address is 127.0.0.1:8443. Set `-listen` to an explicit address for a private test network. Restart to rotate credentials. Send SIGHUP to the service process to refresh the snapshot. A scan error preserves the previous snapshot. Restart after replacing the share mount.

See [PLAN.md](PLAN.md) for routes. Pages contain up to 48 games. Repeat the same system and query with the returned cursor. An empty cursor ends paging. Restart the query on `invalid_cursor`. Queries accept up to 512 bytes. Request IDs accept 1 to 128 URL unreserved ASCII characters. Only populated systems appear. The first 5000 entries per system after exclusions are indexed. IDs follow the exact folder and file name. Moving or renaming a file changes its ID.

Put PNG, JPEG or WebP covers in `covers/<system>`. The server matches the full game name without the extension. It ignores case and extra spaces only for a unique match. It keeps region and edition tags. No external lookup runs.

Local images can be up to 10 MiB and 16 million pixels, with at most 16384 pixels per side. The server uses the BSD licensed `golang.org/x/image` package for WebP decoding and scaling. For images above 2 MiB or 8 million pixels it serves a PNG up to 640 pixels per side to stay within the TV limits. It leaves the original intact.

The test model holds one reservation for 30 seconds. A retry of an active request returns its launch. It rejects reused request IDs for five minutes after preparation. Cancellation never ends a running game. The model loses all state on restart. The host must reconcile live runners before accepting any requests. [WOLF.md](WOLF.md) covers the open requirements.

## Direct catalog

The brokered catalog accepts 1 to 4 distinct tokens. Use the same device names as the supervisor. Names must match `^[a-zA-Z0-9._~-]{1,128}$`. Both devices share one profile. If another device holds it, a launch returns HTTP 409 with `{"error":"session_busy"}`.

Without `/etc/iglo-direct/peers.json`, only the Pi at `192.168.0.100` reaches TLS. To replace that list, give `iglodirect` a regular file with mode 0600 at that path. The file replaces the default list. You must include the Pi at `192.168.0.100`. Use only the `peers` field with 1 to 8 distinct IPv4 addresses. The file limit is 4 KiB.

```json
{"peers":["192.168.0.100","192.168.0.PHONE","192.168.0.ROUTER"]}
```

Replace `PHONE` and `ROUTER` in both the example and `scripts/direct/filter.nft` with the last octets of the phone and subnet router LAN addresses. Restart the catalog after changing the file. See the [rollout checklist](docs/mobile-player.md#provisioning-and-rollout-checklist-for-nick) for firewall checks and pairing.

## Checks

```sh
gofmt -l .
go test -race ./...
go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./...
```
