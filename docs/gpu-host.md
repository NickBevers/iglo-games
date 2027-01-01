# The Pi game launcher on gaming

The Pi uses `games.direct_host` set to `192.168.0.221:48989`.
The catalog origin is `https://192.168.0.221:28476`. Both are explicit.
The original host uses port 47989 and a different UUID. Its client
pairing, app and save tree can stay in place during validation.
The [disposable host](direct-host.md) uses different settings.

## Access

The two [systemd units](../scripts/direct) run in the existing gaming
guest. Only the supervisor and its pinned Wolf service need Docker.
The HTTPS catalog runs as the dedicated nonlogin account `iglodirect`.
Check that its UID matches the supervisor unit before starting.
It can read the games directory and its own mode 0600 credentials under
`/etc/iglo-direct`. It cannot read the host configuration or profiles.

The catalog authenticates one TV. The Pi keeps its own new token and
pinned certificate under `/var/lib/iglo-home/direct-games`, mode 0600.
The HTTPS service checks the Pi address before TLS. The supervisor uses
a mode 0600 local socket at `/run/iglo-direct/broker.sock` and verifies
peer credentials. A missing broker never authorizes a game.

The guest includes `/opt/iglo-direct/filter.nft` from its nftables
configuration. The `inet iglo_direct` input chain permits only
192.168.0.100 to 192.168.0.221 on TCP 28476, 48984, 48989 and 49010
and UDP 48999, 49100 and 49200. It drops all other traffic to these
ports, including IPv6. Install the table before starting the services.
Validate the resulting rules and store a private SHA256 digest of
`nft --numeric --stateless list table inet iglo_direct` in
`/var/lib/iglo-direct/filter.sha256`. The supervisor checks this
digest before startup and each dedicated Wolf creation. Keep the
table present while any direct session exists. Do not flush live rules.

## Host configuration

Only the explicit `-direct-broker-socket` option enables this mode.
The supervisor requires Linux on gaming and a root owned mode 0600
`/var/lib/iglo-direct/config.json`. Its Device matches the TV entry
in devices.json. Run specifies the numeric paired ClientID, UID 1000,
the immutable game ImageID, seed RunDir, persistent Profile, read only
Library and the exact Runtime binds. Wolf specifies DockerSocket and
the pinned Wolf ImageID. Never supply a preexisting container ID.

The private seed is a fresh 32 digit lowercase hex directory in
`/var/lib/iglo-direct`. It contains the trusted launcher, startup
scripts, RetroArch defaults, three pinned cores and `state/cfg`.
Use a fresh Wolf UUID and certificate. Pair this service once with the
Pi using the explicit address. Verify exactly one client and one
`Iglo game session` app. Stop the setup instance before accepting games.
The permanent profile is `state/<numeric client>/Iglo game session`
under the seed. The seed and client parent stay private to root.
Only the private profile itself belongs to UID 1000. Place the
[bindings](../scripts/lab/controllers) and emulator settings there.
Create the RetroArch assets directory before offline startup.

Each one use generation gets a new directory, Wolf container, runtime,
claim socket and fresh runner name. The supervisor resolves only IDs
from its own scan of `/data/games`. The runner receives read only
`/data/games/roms`, trusted programs, explicit input and graphics
devices, a private display and audio socket, and the one writable
profile. Famicom Disk System also receives a read only bind of
`/data/games/bios/fds` at `/library/bios/fds`. It has no network or Docker access. Sway supplies the current
Xwayland display. GameCube uses the pinned Dolphin AppImage with OpenGL
and 256 MiB of shared memory. RetroArch disables automatic state loading.
Normal in-game saves and manual states remain in the profile.

## Input and display

The gaming guest receives input from its existing device and udev
mounts. Give only the dedicated Wolf process read only access from
`/mnt/dev/input` to `/dev/input` and from `/mnt/udev` to `/run/udev`.
The corresponding directories under the guest's own `/dev` and `/run`
do not contain the streamed pad. Wolf needs the real major and minor
numbers for its virtual controller. Verify the device against sysfs
and the matching udev entry. A 0:0 node means registration failed.

A controller that drops and returns gets a new virtual pad. Wolf facb8e0
runs `fake-udev` as root in the game container to remove the old pad and
announce the new one. The kernel only lets a process with NET_ADMIN send
that message. Without it the removal stops halfway, the old device node
stays, and the running game never sees the new pad. So the
`Iglo game session` app has this in `base_create_json`:

```json
"CapAdd": ["NET_ADMIN"], "CapDrop": ["NET_RAW"]
```

Root in the container, the entrypoint included, can then change addresses,
routes and firewall rules, but only in the container's own network namespace.
That namespace has loopback and nothing else. It does give container root
more kernel code to reach. The game runs as UID 1000 with no effective
capability. Add no other capability and keep the NET_RAW drop. The supervisor
rejects any other combination, except a config that adds nothing.
Checked on 2026-12-30.

The two GPU nodes already available in the guest are card1 and
renderD128. Do not mount the entire guest device tree. Check input
after a real Pi launch. A host simulation without Moonlight exercises
the graphics path but cannot verify controller hotplug.

## Home and recent games

A successful handoff records the game ID, save and play time for the paired TV.
An unused or canceled reservation changes nothing. The first gift creates
the event save and records it too. The supervisor owns
`/var/lib/iglo-direct/history` with mode 0700 and atomic mode 0600 files.

Both routes require authentication and an empty body. Use the base
`/api/gaming/tv/v1`.

* `GET /recent` returns `{"games":[]}` with up to 20 available entries, newest first.
  Each entry matches `GET /games`. Only event saves add `"save":"event"`.
  Both saves can appear for one game.
* `DELETE /recent/{id}` removes the main entry. Use `?save=event` for the event
  entry. Other queries return 400 `invalid_request`. A malformed ID returns
  404 `game_missing`. A valid ID returns 204 even if the entry or game is gone.
  Only this TV's list changes. Saves, checkpoints, backups and play continue
  unchanged. Playing again adds the entry again.

Missing history support returns 404 `unavailable`. Broker failures return
503 `host_offline`.

The TV releases its specific launch after Moonlight exits. The supervisor
checks the TV, reservation, Wolf identity, app, runner and session again.
It requests an orderly exit of the emulator as UID 1000 in only the
matching container. A normal controller quit can finish concurrently.
Do not force a second signal. Wait for save writes and complete teardown
before offering the same profile to another game. An immediate relaunch
can wait up to eight seconds for a release already in progress. The
Docker client allows twelve seconds for the dedicated Wolf stop request
with a ten second grace period. A timeout does not unlock the profile.

## Operations

Start the catalog and supervisor together. For a library refresh, wait
for idle and restart both to rescan identical snapshots. No Wolf stream
ports should be listening for this host between games. The protected
catalog stays available. A private mode 0700 requests directory stores
only hashed replay markers. The window is seven days with a limit of
8192 live markers. Active retries reuse the existing reservation.

A single profile guard serializes launches. During verified retirement
the supervisor checks the stopped Wolf and game, removes only those
exact immutable container IDs without force, removes only that transient
generation directory, then releases the guard. On an uncertain exit,
preserve the guard and evidence. Check the exact generation, session
list, processes and stopped container metadata before any recovery.
Never remove a profile or clear a guard based on elapsed time.

## Rollback

Return the TV to its prior configuration and let any running game exit.
Verify no direct admission, session, game or dedicated Wolf remains.
Stop and disable only iglo-direct-catalog and iglo-direct-supervisor.
The saved credentials and private profile can remain available for
recovery. If retiring the firewall rules, check that the current
`/etc/nftables.conf` and `/var/lib/iglo-direct/original.nft` still
match the after and before hashes in the private nft-backup.json.
Restore the original atomically with its recorded mode only if both
match. Otherwise reconcile the one include by hand. Validate with
`nft -c -f /etc/nftables.conf` and remove only the dedicated table
after the new listeners have closed. Keep all other services intact.
