# Direct launch on the disposable host

For the dedicated Pi service on gaming, see [GPU host](gpu-host.md).

The [local broker](lab-broker.md) is a test service for one TV. The
ordinary catalog stays offline for launches. A supervisor process owns
one dedicated Wolf address. Access to the Docker socket stays on the
trusted host. The game container gets no network and no Docker socket.

## One launch

An authenticated request selects an opaque game ID. The host resolves
it against its own read only catalog. A root owned seed under
`/var/lib/iglo-proof` holds the pinned configuration, control scripts,
trusted cores and an isolated profile. Its private settings stay on the
VM. Each request gets a fresh directory, a claim socket, a Wolf instance
and a distinct runner name. The profile persists across requests.

The supervisor waits until Wolf reports exactly one paired TV, one
expected app and no active session. The TV can then launch the app.
A game process can receive the selection only after the supervisor
checks the session, exact Docker instance, allowed mounts, executable,
UID and cgroup. The claim socket closes after one connection. If no
client connects within 30 seconds or the TV cancels, the supervisor
checks for an idle session and no runner before stopping its dedicated
Wolf. It rechecks the stopped container and the absence of a late runner
before unlocking the profile. A claimed game keeps its lease until
both the game and Wolf have exited.

Missing evidence leaves the profile locked. Reconcile failed trials
manually. Do not remove a guard on the strength of a timeout. The
process remembers up to 1024 request IDs and refuses new requests
when full. Its replay history is in memory. An operator must check
previous sessions and guards before restarting it. The lab retains
generation directories and stopped containers for inspection.

## Runtime checks

The pinned ES-DE image checks for the RetroArch assets directory on
startup. Provision that directory in the isolated profile before
running offline. Keep the controller bindings and save settings there.
RetroArch starts each title from boot. Normal battery saves and manual
states stay in the profile. GB and GBC use separate save folders.

Dolphin uses the pinned AppImage. The lab mounts
`scripts/lab/dolphin.sh` as an executable in the trusted core directory.
It uses the display number announced by Xwayland. The runner needs
256 MiB of shared memory and a writable executable temporary directory.
The lab uses software rendering with the OpenGL backend. A successful
synthetic boot does not measure real game speed, controller mappings,
video quality or TV audio.

## Before considering deployment

The existing shared Wolf service has its own pairing, legacy applications,
writable profiles and streaming ports. Starting a supervised instance on
the same address would compete for those ports. A dedicated direct
host can preserve that service unchanged. The existing lab VM lacks
hardware acceleration and a permanent game share. Production use
requires an approved host, stable address, tested streaming capacity,
a maintained package and durable replay and cleanup handling.

The original read only library is mounted in a different guest. Its
access does not grant another VM access to the private ROMs. Obtain
explicit authorization for the destination and scope before making
any copy or adding a separate read only mapping. Keep ROMs and covers
read only. Keep credentials, existing Wolf state and writable save
directories outside that mapping.

A fresh direct profile has no previous Continue entry. Prior lab and
production saves stay in their original profiles. Any migration needs
an agreed source profile and conflict policy. Stop both writers, back
up the destination, verify the emulator's save paths and test a copied
save before switching profiles. Keep existing manual states and
automatic snapshots intact. Never share a writable save tree between
two Wolf services.
