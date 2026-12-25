# Iglo Games on the phone

Design for playing the Emerald save on an Android phone. Written on
2026-12-25 while Nick was away. Every call below was made without him and
can be changed. Nothing here is deployed or published.

## Goal

Nick plays his Pokemon Emerald save on his Android phone. The app comes
from his own F-Droid repository, like Iglo Music. The phone uses the same
save as the TV, not a copy. Only one device plays at a time.

The save in use is
`<Profile>/saves/mGBA/Pokemon - Emerald Version (USA, Europe).srm` from
2026-12-24, in the direct host profile on the Gaming container (CT 108).
The older save in the stock "Retro games" app stays where it is and is not
used.

## Decisions with reasons

### 1. Phone identity and one shared profile

**The phone gets its own token and its own Wolf pairing. Both devices
write to the one existing profile.**

- `devices.json` gets a second entry, `phone`, with its own random token.
  The file format does not change. The TV token does not change.
- The phone pairs Moonlight with the dedicated Wolf once. Wolf gives it its
  own client ID (std::hash of its certificate).
- Wolf stores an `app_state_folder` per paired client. Pairing sets it to
  the client ID, but it is a plain field in `config.toml`. Wolf facb8e0
  `state/sessions.hpp` builds the session state path from
  `app_state_folder / app title`, and `rest/endpoints.hpp` sets the folder
  at pairing. Checked 2026-12-25. We set the phone's folder to the TV's
  folder, `16752882705214180832`. Wolf then mounts
  `state/16752882705214180832/Iglo game session` at `/home/retro` for the
  phone too. That is the existing Profile. No copy, no symlink, no extra
  bind.
- Why not a symlink or a bind mount of a second folder: the supervisor
  checks the exact Docker mount source against Profile. A second path would
  either fail that check or hide which profile is in use. The Wolf field
  keeps one real path.

**Supervisor changes.** Today it waits for "exactly one paired TV". It
becomes "exactly the configured set of paired clients, all on the shared
folder".

- `config.json` gains an optional `Devices` list. Without it the
  supervisor behaves exactly as today. The owner is the entry whose Name
  equals `Device`. Its ClientID must equal `Run.ClientID`, and Profile stays
  `state/<owner ClientID>/Iglo game session`.
- `GET /api/v1/clients` must list exactly the configured client IDs, no
  more and no fewer. Every one must have `app_state_folder` equal to the
  owner's folder. An unknown client, a missing client or a client on its
  own folder keeps the host offline (`host_offline`).
- A reservation carries the ClientID of the device that asked. The runner
  name check (`iglo_gba_<run>_<client>`), the session check and the claim
  all use that ID. A session from the other paired device during that
  reservation fails the check and spends the lease, as today.
- History is keyed by the owner device for every member. The TV's
  existing history file stays valid. The phone's Continue shows the game
  last played on either screen, which is right because the save is shared.

**One writer.** The lease already has what we need.

- The profile guard is the directory `<Profile>.admission`. Both devices
  use the same Profile, so both hit the same guard.
- The supervisor keeps one active attempt. A Prepare from any device while
  another attempt or game is active returns `session_busy` (HTTP 409). Today
  a different device name gets `host_offline`. That changes for configured
  members only.
- Cancel and release only act for the device that holds the attempt. The
  TV cannot stop a phone game, and the phone cannot stop a TV game. Quit
  in the game, or press Quit on the device that started it.

### 2. Streaming path: hand off to Moonlight for Android

**We start the stream with an intent to the Moonlight app from F-Droid. We
do not embed Moonlight.**

Checked against moonlight-android tag `v12.2` (released 2026-09-12) on
2026-12-25. License GPL-3.0. F-Droid build package `com.limelight`.

- `com.limelight.ShortcutTrampoline` is exported in `AndroidManifest.xml`.
- It reads string extras: `UUID` (host UUID) or `Name` (host name), then
  `AppId` (decimal string) or `AppName`. With `AppId` it builds the app
  directly. With only `AppName` it needs Moonlight's cached app list for
  that host.
- It checks that the host is online and paired, then starts the stream.
  If a different app runs on the host it asks to quit it first.
- We send `UUID` from setup, `AppName` from the launch reply, and `AppId`
  from setup when known. The UUID avoids a clash with the old Wolf host,
  which may share a host name.

Why: the intent supports a named app on a paired host, which is all we
need. Embedding moonlight-common-c and the Android client would make our
app GPL-3.0, add a native build, and duplicate decoder and on screen
controller work that Moonlight already does well. Moonlight's on screen
controller gives the touch controls. Its stream settings stay in Moonlight.

Quit in the game with the same chord as the TV: hold Select (Back) and
press Start. `retroarch.cfg` sets the hotkey to button 6 and exit to
button 7 on the Wolf virtual pad, which is what the 8BitDo Plus and Minus
send too.

### 3. Remote access and TLS

- One address everywhere: catalog `https://192.168.0.221:28476`, stream
  host `192.168.0.221:48989`. At home over the LAN. Away through the
  existing Tailscale subnet route of Iglo-OS, which carries the same LAN
  address.
- The catalog accepts TCP peers from an allowlist file instead of only
  192.168.0.100. The nft table gets the same list. Members: the Pi
  (192.168.0.100), the phone's reserved LAN address, and the LAN address of
  the Tailscale subnet router. Tailscale's Linux subnet router masquerades
  by default, so remote traffic arrives from the router. Nick confirms this
  on the host before relying on it.
- TLS: the app pins the SHA-256 fingerprint of the catalog certificate
  (`/etc/iglo-direct/ca.pem`, which the catalog also serves as its leaf).
  This is the Iglo Music pattern (`library/tls/LibraryTls.kt`), and it
  pins the same certificate the Pi trusts. No system CA is trusted. No
  cleartext.
- The bearer token is the real gate. The IP list only narrows who can try.

### 4. Android app scope for v1

- **Setup**: scan a QR code with a setup JSON (below), or type the fields.
  Test the connection before saving. A wrong fingerprint is shown as such.
- **Games**: a Continue card from `GET /recent` (first entry), console
  chips from `GET /systems`, search across or within a console with
  `GET /games`, a cover grid with paging by cursor and a fallback tile.
- **Launch**: `POST /launches`, then the Moonlight intent.
- **Running card**: after a handoff the app shows "Playing <title>" with
  **Resume** (fires the intent again) and **Quit and save** (`DELETE
  /launches/{id}`). The app does not release on its own when it comes back,
  because a phone call or a notification must not end the game.
- **Errors** from the stable codes:

| Code | HTTP | Message on the phone |
| --- | --- | --- |
| `host_offline` | 503 | Games is offline. Check Gaming in Iglo-OS, and Tailscale when you are away. |
| `session_busy` | 409 | A game is running on another screen. Quit it there first. |
| `game_missing` | 404 | This game is no longer in the library. Refresh the list. |
| `unsupported_console` | 422 | This console can't start from the phone yet. |
| `core_missing` | 422 | The emulator for this console is missing on the server. |
| `unauthorized` | 401 | This phone no longer has access. Set it up again. |
| `invalid_cursor` | 400 | Not shown. The list reloads from the start. |
| `cover_missing` | 404 | Not shown. The fallback tile stays. |
| TLS pin mismatch | none | The server's certificate changed. Check the fingerprint in setup. |
| Moonlight missing | none | Install Moonlight from F-Droid, then try again. |

Out of scope for v1: Wolf pairing from the app, touch controls of our
own, a game picker for other consoles than what the server allows, push
or live updates, widgets.

### 5. Code location, package and release

- Code lives in `iglo-games/android`, next to the server it talks to. One
  repo, one license (MIT, from `LICENSE`).
- Package `com.nickbevers.iglogames`, app name **Iglo Games**. Debug builds
  add `.debug`, like Iglo Music.
- Kotlin, Jetpack Compose, Material 3. `minSdk 26`, `compileSdk 36`,
  `targetSdk 36`, the same as Iglo Music.
- HTTP with `HttpsURLConnection` and the pinned trust manager, no new HTTP
  library. Covers decoded with `BitmapFactory` into a small memory cache.
  QR scan with CameraX and ZXing core, as Iglo Music does (Apache 2.0).
  `DEPENDENCIES.md` lists every library with its license.
- Token stored with the Iglo Music `KeystoreTokenStore` pattern: an AES
  GCM key in Android Keystore, the ciphertext in private preferences.
  `allowBackup="false"` and data extraction rules that exclude everything.
  The token never goes to logs, crash text, the UI after setup or intents.
- `<queries><package android:name="com.limelight"/></queries>` so the app
  can see Moonlight on Android 11 and later.
- Versioning: `versionCode 1`, `versionName 0.1.0`. Every F-Droid upload
  raises versionCode by one.
- Signing: reuse the Iglo Music release key and its Gradle properties
  (`igloReleaseStoreFile`, `igloReleaseStorePassword`, `igloReleaseKeyAlias`,
  `igloReleaseKeyPassword`). One personal signer to keep and back up.
  Without the properties the release build is unsigned, as in Iglo Music.
- F-Droid: the repository on CT 107 imports one package today
  (`PACKAGE = "com.nickbevers.iglomusic"` in
  `iglo-os/deploy/stacks/fdroid/repository.py`). It needs a small change to
  accept a fixed list of packages. Metadata file
  `com.nickbevers.iglogames.yml`:

```yaml
Categories:
  - Games
License: MIT
AutoName: Iglo Games
Summary: Play games from Iglo-OS on your phone
Description: Starts your Iglo Games library on the phone through Moonlight.
AllowedAPKSigningKeys:
  - 217ab6a402aeeb70eb43d632bb32d164a8156536738abc528f55a52498f2f52e
```

### 6. Provisioning

Manual for the first trial. Steps are in the rollout checklist below.

## Protocol changes with exact request and response JSON

The TV API and its base path `/api/gaming/tv/v1` stay the same. The phone
uses the same routes as the Pi. Every request carries
`Authorization: Bearer <token>`.

### Unchanged routes the phone uses

`GET /systems`

```json
{"systems":[{"id":"gba","label":"Game Boy Advance","count":24}]}
```

`GET /games?system=gba&q=emerald&cursor=`

```json
{"games":[{"id":"opaque","system_id":"gba","title":"Pokemon Emerald Version (USA, Europe)","has_cover":true}],"next_cursor":""}
```

`GET /recent`

```json
{"games":[{"id":"opaque","system_id":"gba","title":"Pokemon Emerald Version (USA, Europe)","has_cover":true}]}
```

`GET /games/{id}/cover` returns image bytes, or 404 `{"error":"cover_missing"}`.

`POST /launches`

```json
{"game_id":"opaque","request_id":"Hq3v9TQ0b1mWl6rY2xJt8A"}
```

200:

```json
{"id":"launch-id","app":"Iglo game session"}
```

Errors: `{"error":"session_busy"}` and the others in the table above.
A retry with the same request ID returns the same launch while it is
active. The phone retries a failed request once with the same ID within
15 seconds, then gives up.

`DELETE /launches/{id}` returns 204. Unused: frees the reservation. Claimed:
asks the emulator for an orderly exit, which flushes the save. Unknown or
already finished: 204, nothing happens.

### Changed behaviour

- `POST /launches` from a configured device while another device holds
  the profile returns 409 `{"error":"session_busy"}`, not 503.
- `GET /recent` returns the shared list for every device on the profile.

### Host files

`/etc/iglo-direct/devices.json` (owner iglodirect, 0600). Format unchanged:

```json
{"tv":"<existing token>","phone":"<new token>"}
```

`/etc/iglo-direct/peers.json` (new, owner iglodirect, 0600, optional).
Absent means only 192.168.0.100, which is today's behaviour. At most 8
IPv4 addresses. Anything else in the file refuses startup.

```json
{"peers":["192.168.0.100","192.168.0.PHONE","192.168.0.ROUTER"]}
```

`/var/lib/iglo-direct/config.json` (root, 0600). New optional `Devices`:

```json
{
  "Device": "tv",
  "Devices": [
    {"Name": "tv", "ClientID": 16752882705214180832},
    {"Name": "phone", "ClientID": 0}
  ],
  "Run": {"ClientID": 16752882705214180832, "...": "unchanged"},
  "Wolf": {"...": "unchanged"}
}
```

Rules: 1 to 4 entries, unique names and IDs, names match
`^[a-zA-Z0-9._~-]{1,128}$`, no zero ID, and the entry named by `Device`
has `Run.ClientID`. `0` above is a placeholder for the phone's real ID.

Wolf `config.toml` in the seed (`<RunDir>/state/cfg/config.toml`), the
phone's paired client after the edit:

```toml
[[paired_clients]]
client_cert = "...unchanged..."
app_state_folder = "16752882705214180832"
```

### Phone setup JSON (QR code content)

Made on the host by Nick, shown once as a QR code, then deleted.

```json
{"v":1,"url":"https://192.168.0.221:28476","fingerprint":"<64 hex>","token":"<token>","moonlight_uuid":"<Wolf uuid from config.toml>","moonlight_app_id":"<decimal, optional>"}
```

The broker socket protocol between catalog and supervisor does not change.

## Android app

```
android/
  settings.gradle.kts, build.gradle.kts, gradle/, gradlew
  DEPENDENCIES.md, README.md
  app/build.gradle.kts
  app/src/main/AndroidManifest.xml
  app/src/main/java/com/nickbevers/iglogames/
    api/        GamesClient, models, error codes, paging
    tls/        fingerprint pin, trust manager (from Iglo Music)
    secure/     KeystoreTokenStore (from Iglo Music)
    setup/      setup JSON parser, settings store
    launch/     LaunchRepository: request IDs, active launch, release
    ui/         Compose screens and view models
    handoff/    Moonlight intent builder and launcher
  metadata/com.nickbevers.iglogames.yml
```

Launch flow:

1. Tap a game or Continue. If a launch is active, show the running card.
2. `POST /launches` with a new random request ID (16 random bytes,
   base64url, no padding).
3. On 200 save `{launch id, game id, title, time}` in private preferences.
   This is not a secret and survives process death.
4. Start `com.limelight/com.limelight.ShortcutTrampoline` with
   `UUID`, `AppName` = reply `app`, and `AppId` when set. Add
   `FLAG_ACTIVITY_NEW_TASK`.
5. If Moonlight is missing or the start fails, send `DELETE` at once and
   show the Moonlight message.
6. When the app is back in front, show the running card. **Quit and save**
   sends `DELETE` and clears the saved launch. A reservation that Moonlight
   never claimed ends on the server after 30 seconds. A game quit in the
   emulator ends by itself too. In both cases Quit and save still gets 204,
   so the card always has one safe way to clear.

## Provisioning and rollout checklist for Nick

Do these in order. Stop at the first step that does not match. Nothing
here touches the old Wolf host or the stock Retro games app.

**Before you start**

1. Merge the server PRs, build the binaries, keep the old
   `/opt/iglo-direct` binaries as a copy for rollback.
2. Back up the profile while nothing runs:
   `tar -C '<RunDir>/state/16752882705214180832' -cpf /root/iglo-profile-<date>.tar 'Iglo game session'`.
   Check that the Emerald `.srm` and `.state.iglo-auto` are in it.
3. Reserve a LAN address for the phone on the Archer. Note it as PHONE.
4. Find the LAN address of the Tailscale subnet router (the Iglo-OS
   manager container). Note it as ROUTER.

**Pair the phone with the dedicated Wolf**

5. Make sure no game runs. Stop `iglo-direct-supervisor` and
   `iglo-direct-catalog`.
6. Replace `/opt/iglo-direct/filter.nft` with the new
   `scripts/direct/filter.nft`, filled in with the Pi, PHONE and ROUTER.
   Check it with `nft -c -f /etc/nftables.conf`, load it, then write the
   new digest to `/var/lib/iglo-direct/filter.sha256`.
7. Start the setup Wolf the same way as for the Pi pairing, with the seed
   `state` and `state/cfg`, so the pairing lands in the seed `config.toml`.
8. Install Moonlight from F-Droid on the phone, on home Wi-Fi. Add the
   host by address `192.168.0.221:48989`. Enter the PIN in Wolf as you did
   for the Pi.
9. In Moonlight open the host once so it caches the app list. Check that
   it shows only `Iglo game session`.
10. Read the phone's client ID from `GET /api/v1/clients` on the setup
    socket. Read the app ID from `GET /api/v1/apps`, and the `uuid` line
    from the seed `config.toml`. Note all three.
11. Stop the setup Wolf. In the seed `config.toml`, set the phone's
    `app_state_folder` to `"16752882705214180832"`. Leave the TV entry
    alone. Keep the file mode 0600.

**Host files**

12. Make the phone token without putting it on a command line:
    `umask 077; head -c 32 /dev/urandom | basenc --base64url | tr -d '=\n' > /root/phone.token`.
13. Add it to devices.json:
    `jq --rawfile t /root/phone.token '. + {phone: $t}' /etc/iglo-direct/devices.json > /etc/iglo-direct/devices.json.new`,
    then fix owner and mode (iglodirect, 0600) and move it in place.
14. Write `/etc/iglo-direct/peers.json` with the three addresses
    (iglodirect, 0600).
15. Add `Devices` to `/var/lib/iglo-direct/config.json` with the phone's
    client ID. Keep root and 0600.
16. Start the supervisor, then the catalog. Check the journal shows the
    broker listening and no refusal.

**The phone**

17. Install Iglo Games from F-Droid after publishing it (or the debug APK
    over USB for the first test).
18. Make the setup JSON in `/root/phone-setup.json` with `jq --rawfile`,
    show it with `qrencode -t ANSIUTF8 -r /root/phone-setup.json`, scan it
    in the app, then `shred -u /root/phone-setup.json /root/phone.token`.
19. In Moonlight settings turn on the on screen controls.

**Acceptance run**

20. TV first: start Emerald on the TV as before. Play, quit with Plus and
    Minus. The TV flow must look exactly as it did.
21. Phone on Wi-Fi: Continue shows Emerald. Start it. The save from the TV
    loads. Save in game. Quit with Select and Start. Check the `.srm`
    time on the host changed.
22. TV again: start Emerald. The phone's save loads.
23. Busy check: start on the TV, then tap Continue on the phone. The phone
    shows the busy message. Nothing else changes on the TV.
24. Running card: start on the phone, switch to the Iglo Games app, press
    Quit and save. The game stops and the save is written.
25. Away: turn Wi-Fi off, use Tailscale on mobile data. Browse, start,
    play a few minutes, quit. Note picture quality and stutter.

**Rollback**

Stop both services. Put back the old binaries, `devices.json` without
`phone`, the config without `Devices`, the old nft include and its digest.
Remove `peers.json`. Remove the phone's `[[paired_clients]]` block from the
seed `config.toml`. Start both services. The TV works as before. Restore
the profile tar only if a save went wrong.

## Tasks

| ID | Title | Write scope | Needs | Acceptance (measurable, incl. edge cases) |
| --- | --- | --- | --- | --- |
| M1 | Supervisor: several devices on one profile | `internal/trial`, `internal/trialhost`, `internal/history`, `cmd/iglo-games-supervise`, `docs/gpu-host.md` | none | `go test -race ./...`, `go vet`, `gofmt -l .` clean. Existing tests pass unchanged. New tests: config without `Devices` behaves as today; `Devices` with 2 entries, both clients on the owner folder, makes the host ready; phone client on its own folder, an extra unknown client, or a missing client keeps it offline; owner entry with a different ClientID, duplicate names or IDs, 0 or 5 entries refuse startup; a phone reservation names the runner with the phone ID and checks a phone session; a TV session during a phone reservation spends the lease; Prepare from the other device while busy returns the busy error; Cancel from the other device does nothing; history records and reads under the owner name for both devices. |
| M2 | Catalog: several tokens, peer allowlist, busy code | `internal/tv`, `internal/broker`, `cmd/iglo-games`, `scripts/direct`, `README.md` | M1 for the busy error type | Tests as above clean. `NewBrokered` accepts 1 to 4 tokens with valid names, refuses 0 and 5. Without `peers.json` only 192.168.0.100 passes the listener (existing test). With the file, listed IPv4 peers pass and others close before TLS. A file that is not 0600, larger than 4 KiB, has unknown fields, IPv6, duplicates or more than 8 entries refuses startup. Busy from the broker maps to 409 `session_busy`. `filter.nft` uses one set for the Pi, PHONE and ROUTER placeholders and `nft -c` accepts it with real values. |
| M3 | Android: project and data layer | `android/` except `android/app/src/main/java/com/nickbevers/iglogames/ui` and `.../handoff` | none | `./gradlew :app:testDebugUnitTest :app:lintDebug :app:assembleDebug :app:assembleRelease` pass on the Mac. Unit tests against a local HTTPS test server: pinned fingerprint passes, other certificate fails with a pin error; bearer header sent; each error code in the table maps to its type; unknown JSON fields ignored; paging stops on empty cursor and restarts on `invalid_cursor`; a launch retry reuses the request ID; the active launch survives a new repository instance; setup JSON rejects missing fields, bad fingerprint length, non HTTPS URL and `v` other than 1. No `Log` call takes the token (grep test). `DEPENDENCIES.md` lists every library and license. |
| M4 | Android: screens and Moonlight handoff | `android/app/src/main/java/com/nickbevers/iglogames/ui`, `android/app/src/main/java/com/nickbevers/iglogames/handoff` | M3 | Same Gradle checks pass. Unit tests: the intent has component `com.limelight/com.limelight.ShortcutTrampoline`, extras `UUID`, `AppName`, `AppId` only when set, and no token; a missing Moonlight sends `DELETE` once and shows the install message; Quit and save sends `DELETE` and clears the card; the card returns after process death; 409 shows the busy text; Back from search returns to the list. On an emulator with the dev fake server: setup, list, search, Continue and the error states render, with screenshots in the PR. Text meets WCAG 2.2 AA contrast and has content descriptions on cover tiles. |
| M5 | Iglo-OS F-Droid: more than one package | iglo-os `deploy/stacks/fdroid`, iglo-os `docs/fdroid.md` | none | `python3 -B -m unittest discover -s deploy/stacks/fdroid` passes, `bash -n` and `make shellcheck` on `install.sh`. Tests: Iglo Music imports exactly as before; an Iglo Games APK imports with its own metadata; each package keeps its own last three versions; an APK of an unknown package goes to rejected; a lower version code per package is rejected; the installer pushes both metadata files. One branch and PR in iglo-os. |

## Open risks

- **Moonlight over Tailscale.** Moonlight treats 192.168.x as local and may
  use large packets. WireGuard's smaller MTU can drop or fragment them.
  If the away test stutters, lower Moonlight's bitrate and resolution on
  the phone first.
- **Masquerading on the subnet router.** If the router keeps the
  Tailscale source address, the allowlist needs the phone's tailnet address
  instead of ROUTER. Check with an nft counter or `ss` during step 25.
- **Reconnect after leaving Moonlight.** Resume relies on Wolf keeping the
  session while the phone is away and on the supervisor accepting the same
  client again. The TV acceptance did not cover a pause. Test it in step
  24 and note what happens.
- **A forgotten phone game blocks the TV** until someone quits it on the
  phone. The TV then shows busy. A timeout or a cross device stop is left
  for later on purpose, because a timeout must never release a profile.
- **Controller settings per client.** Wolf keeps `settings` per paired
  client. The phone gets defaults (run UID 1000). If the TV entry has
  overrides that the runner needs, copy them to the phone entry.
- **Reservation window.** The claim must happen within 30 seconds of
  Prepare. Moonlight's trampoline polls the host first. A slow phone or
  mobile data could miss the window. The app then shows offline and the
  user taps again.
- **Moonlight updates.** The extras are not a documented public API. A
  future Moonlight release could change them. Pin the check to the
  version on the phone when it updates.
- **Pairing during setup.** The dedicated Wolf only runs during a game.
  Pairing needs the manual setup instance, the same as for the Pi.
