# One GBA launch on a disposable Wolf host

**Status on 2026-12-21.** The original single GBA probe below now has
a [supervised launch path](direct-host.md). The isolated VM passed the
five synthetic console launches through the authenticated HTTPS catalog,
the local broker and the real Wolf runner. Those host checks used Wolf's
local session API. Verify the physical TV separately. Keep the public
launch route offline. Never run this on guest 108. Use a separate lab machine or VM
with its own Docker daemon, GPU access, network, Wolf identity and state.
Use a test Moonlight identity. Leave the existing pairing and Retro games alone.

## What the pin supports

Check the two image digests in [WOLF.md](../WOLF.md) and verify the Wolf
image revision before testing. These paths refer to
[facb8e0](https://github.com/games-on-whales/wolf/tree/facb8e0ccd22fd6091cd904741e4dcf895e47b1b/src/moonlight-server).

* `rest/servers.cpp` checks the TLS client for launch.
  `state/config.hpp` uses a hash of the stored certificate for the client ID.
  `state/sessions.hpp` reuses it as the session ID. The Moonlight app list
  is shared. `state/configTOML.cpp` derives app ID from icon path and title.
  Changing the runner under the same title and icon keeps the same ID.
* `sessions/common.cpp` sets `WOLF_SESSION_ID`, PUID, PGID and display and
  audio variables. It mounts the host state base plus the client's
  `app_state_folder` plus the app title at `/home/retro`. The corresponding
  local base inside Wolf must see the same files. The runner also gets
  Wayland, Pulse, fake udev and the app's udev directory. None provides a
  trusted launch number. The runner can write its home.
* `runners/docker.hpp` splits configured mount strings literally.
  `runners/docker.cpp` adds runtime mounts and names the container with a
  session suffix. [DockerAPI::create](https://github.com/games-on-whales/wolf/blob/facb8e0ccd22fd6091cd904741e4dcf895e47b1b/src/core/src/platforms/all/docker/docker/docker.cpp)
  merges Env, Binds and Devices and sets Image, ExposedPorts and PortBindings.
  It passes through top level Cmd and Entrypoint arrays. Name conflicts can
  force removal of a live container. Give each trial a distinct name.
* `rest/endpoints.hpp` checks for an existing session separately from
  insertion. Launch can resume the old app. A new launch emits StreamSession
  before insertion. Resume carries over devices and display without a fresh
  configured runner. Cancel and stop remove sessions by reusable ID.
* `sessions/moonlight.cpp` waits for Wayland then fires StartRunner. The
  handler looks up the device queue by ID and starts a detached thread.
  A delayed start can miss its queue or find the replacement's queue.
  Runner return can stop a replacement stream. In `api/endpoints.cpp`
  POST /api/v1/runners/start copies a session by ID with no age check or
  explicit success response. A second runner could compete for input and
  remove the audio sink on return. Do not call it or retry timeouts.

## Prepare a trial

1. Pair just one lab client before the trial. Stop the lab Wolf instance.
   Verify its stored certificate against the test client and bind that
   pairing to one test TV credential. Check the client list and reject any
   extra pairing or ambiguous ID. Keep pairing closed during the run.
   Restrict Wolf control and Docker access to trusted lab administration.
2. Use a blank profile with a safe relative client folder such as `tv1`.
   Create `tv1/Iglo game session` under the private lab state base. Use the
   test UID and GID. Keep the tree free of links, external save redirects
   and other writers. Put one authorized homebrew game in
   `/srv/iglo-lab/roms/gba/Test Game.gba`. Verify writes fail from the
   game container. Keep saves and mappings in the lab home. Never mount
   the live library or profile.
3. The pinned ES-DE image has Entrypoint `/entrypoint.sh` and no Cmd.
   Its entrypoint uses gosu to run `/opt/gow/startup.sh` as the game user.
   That script executes `/opt/gow/startup-app.sh` without forwarding Cmd.
   The final script loads launch-comp and launches a fixed ES-DE command.
   Preserve that chain and compositor setup. Replace only the final script
   with a read only bind. Verify the scripts again on the lab image. Never
   add privileges to get past a failed check. The one reviewed exception
   is NET_ADMIN, see [Input and display](gpu-host.md#input-and-display).
4. Build the runner for the game container architecture. For amd64 run
   `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o iglo-games-gba ./cmd/iglo-games-gba`.
   Use a fresh private runtime directory per trial. In
   [the fragment](../lab/wolf-app.toml) replace every run marker with the
   same fresh hex value. Supply the verified ES-DE image reference. Replace
   the disposable Moonlight profile with the fragment. Keep the lab
   config's other required sections. Precreate all bind sources and install
   the binary, [startup-app.sh](../lab/startup-app.sh) and
   [run-gba](../lab/run-gba) as trusted executable files. The compositor
   may put its command in a Sway config or split it into words. Only the
   fixed wrapper path goes through it. Keep the test selection literal
   inside the wrapper. Never interpolate a catalog name into script text.
5. For a first probe temporarily use a lab copy of run-gba that reports
   only readiness checks, waits briefly and exits. Confirm the nonroot
   UID, mounts and stream end. Reject unexpected host access, control
   sockets or another home. For a second trial restore the supplied wrapper.
   Put a reviewed `.config/retroarch/retroarch.cfg` and required BIOS in
   the lab home. Verify `/usr/games/retroarch` in the image. Install and
   verify a trusted compatible mGBA core in the lab home at
   `.config/retroarch/cores/mgba_libretro.so`. This was a manual profile
   install on the reference system. Do not assume the image ships it.
   Check the effective game argv, device events, sound and stream end.
   A Sway session must exit when the app ends. Confirm this with the
   lab image even with `SWAY_STOP_ON_APP_EXIT=yes`.

This tests the emulator path only. The runner's file lock covers cooperating
writers in the private home. Retro games does not participate.

## Single use claim

[internal/trial](../internal/trial) provides the transport. Run
`go test -race ./internal/trial` for the local socket tests. The client
sends no data. Its only valid reply is one catalog path under `roms/gba`
followed by a newline and EOF. Both sides check the path and file. The
bootstrap has a 30 second timeout for the claim only. Its existing signal
handler and profile lock cover play.

For a claim trial install [run-claim](../lab/run-claim) in place of
`run-gba` under the same name. Keep the compositor command unchanged.
Add this entry to the runner mounts in the lab fragment.

```toml
  "/run/iglo-lab/<run>/claim:/run/iglo-claim:ro",
```

The [lab supervisor](../cmd/iglo-games-supervise) owns the generation
and the host verifier. Do not use a test verifier on the lab host.

The isolation boundary for this proof is one trusted client, one app, one
launch attempt and one Wolf process lifetime. Use a controlled client with
automatic retries off. A second attempt invalidates the trial. This setup
cannot defend against concurrent launches by that same client.

1. With the lab Wolf stopped and no remaining runners, lock the private
   profile outside its writable tree. Preflight the game and core. Prepare
   one reservation in the host harness. Call `trial.Listen(runDir, uid)` before starting
   Wolf. It creates the claim directory and a 0600 socket for the mapped
   host UID of the bootstrap. Keep the parent host owned and private. A read only bind prevents replacement from the container
   but still permits socket connections. Verify this in the lab.
2. Associate the listener with the exact reservation, paired client, app
   and profile on the host. Call `Serve` with the reservation deadline,
   host library root, peer verifier and atomic consume callback. Cancel
   its context on abort. The first connection closes further admission.
   Start the fresh Wolf instance and issue one
   authenticated Moonlight launch before expiry. Discard the whole trial
   on timeout. Never rearm the same directory. Restrict the listener to
   the bootstrap. Verify peer credentials and membership in the expected
   fresh container using trusted host observations. Reject unknown peers.
   Container creation events can arrive after the process starts. Wait
   within the deadline for verification. A claimed ID from the process,
   its UID alone or a session snapshot proves too little.
3. Atomically check cancellation, expiry, ownership and exclusive access
   and consume once. Close the listener. Return only the validated relative
   ROM selection. Never accept commands or paths from the TV. Launch the
   fixed RetroArch executable with separate core and game arguments. Keep
   the bootstrap alive through child exit or replace it with the emulator.
   A lost reply burns the claim. Keep the profile locked until cleanup.
4. Close admission on any error. Check actual container exit by immutable
   ID and confirm all children are gone. Wolf starts Docker before installing
   its stop handler. Its polling loop can treat an inspection failure as
   exit and container removal depends on `WOLF_STOP_CONTAINER_ON_EXIT`.
   A stop event alone cannot release the lock. Check stream and session
   removal, stop the lab Wolf, reconcile every lab container and remove the
   spent listener and runtime directory. Quarantine uncertain state across
   crashes. Reuse only the lab pairing and private save data for the next
   trial. Keep debug logging off. Record outcomes and timings only.

## Decision record

| Trial | Required observation |
| --- | --- |
| Missing core or game | No reservation or stream. Correct error code. |
| Unpaired client, wrong peer, expired or cancelled request, second claim | No game handed to the rejected caller. |
| Game with a space in its name | One emulator, correct core, audio, video and hotplug input. |
| Save then Plus and Minus | Normal exit, stream ends, save in the private home. New trial loads it. |
| Disconnect, pause and resume | No second claim. Keep ownership while the emulator lives. |
| Early cancel, failed start, adapter crash, Docker inspection failure | No new owner until actual exit and reconciliation. |
| Concurrent launch, delayed start or stop, rapid reconnect | No replacement killed or claimed. Any ambiguity blocks reuse. |

Stock Wolf is sufficient to attempt the isolated proof. For a persistent
host require an atomic admission boundary. One option is a Wolf change
that serializes launch per client, assigns a fresh generation after TLS
authentication, binds a private socket to that generation before Docker
start and checks it on claim, queue access, stop and cleanup. Resume must
retain the generation. A host supervisor could avoid that change only if
it can enforce equivalent admission and complete teardown between runs.
Rotating app definitions alone cannot fence late stops. Before sharing
saves, require the same lifetime lock in Retro games and the direct path,
then test both on a copy with two clients. Until those checks pass, keep
the existing app independent and direct launch disabled.
