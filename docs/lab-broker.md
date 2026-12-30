# Local launch broker

For the dedicated Pi service on gaming, see [GPU host](gpu-host.md).

The default `iglo-games` process serves the HTTPS catalog. It cannot
prepare a launch. The optional broker is for one TV on the disposable
Linux host `iglo-wolf-lab`. See [Wolf lab](wolf-lab.md) for the separate
runner and profile checks.

## Lab configuration

* Give the catalog a dedicated account with a different UID from root
  and the emulator. Keep Docker access, the Wolf configuration, claim
  directories and writable profiles away from this account.
* Keep the same immutable game library visible to both processes.
  The supervisor resolves the opaque ID again from its own snapshot.
  Refresh both snapshots together between trials.
* Create a directory such as `/run/iglo-games-lab` owned by root with
  mode 0711. Keep all parents owned by root without writable group or
  other bits. Use a clean absolute path with no symlinks.
* Run the root supervisor with its private `-config`, the catalog account
  number in `-catalog-uid` and `-lab-broker-socket /run/iglo-games-lab/launch.sock`.
  The supervisor refuses an existing socket. Reconcile any previous
  session before replacing stale state.
* Use the same `-lab-broker-socket` on the unprivileged catalog alongside
  its usual library, HTTPS and device settings. Keep the listener private.
  Give it one TV credential. Its device name must match the supervisor's
  device and use 1 to 128 URL unreserved ASCII characters.

## Admission

The supervisor sets the socket to mode 0600 for the catalog UID. Linux
peer credentials must match the catalog UID on one end and root on the
other. No password, bearer, ROM path or command crosses this socket.
The catalog checks the bearer before forwarding a device name.

A connection carries a single request and reply in Unix sequenced
packets. Requests are limited to 320 bytes. Replies allow up to 882 bytes
for a list of 20 recent game IDs. A prepare request carries the device,
request ID and game ID. A cancel request carries the device and public
reservation ID. Up to eight requests can be pending. The initial packet
must arrive in two seconds. Prepare waits at most 15 seconds. The client
waits at most two seconds for cancellation.

Disconnecting ends the request wait. The supervisor owns the independent
reservation lifetime. A retry uses the same request ID. Cancellation can
release an unused reservation. A running game keeps its profile.

## Verification

Run `go test -race ./internal/broker ./internal/tv ./cmd/iglo-games`.
The Linux credential test needs a disposable root environment with
writable, executable `/run`. It starts the catalog helper under a separate
UID and uses a fake supervisor. It does not start Wolf or an emulator.
