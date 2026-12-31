# Native TV Games

## TV flow

1. Open Games and choose a console. Use the same header, text scale, focus outline and couch-safe spacing as Films and series. Give the console picker a Search action.
2. Browse a left-aligned cover grid with a fallback tile for missing art. Search from a console to filter it, or from the picker to search all games. Reuse the TV keyboard and update results as the query changes. Keep focus on the keyboard while the list updates, cancel stale loads and label cross-console results with their console.
3. Press OK on a game to start it. Preserve its game ID, current focus, search query and scroll. Feed the selected game to the server launcher, then give Moonlight the TV for the stream.
4. Press Plus and Minus together in RetroArch to quit the whole game and flush normal saves. After the stream ends, restore the selected tile or search result. Back from search returns to its source, Back from a console returns to the picker, and Back from the picker returns to the dashboard. Test the TV remote and the 8BitDo from the couch.

## Boundaries

Iglo Home owns the native TV interface and navigation. A standalone iglo-games Go service owns the game catalog, launch API, emulator selection and save profile conventions. Iglo-OS installs and manages the service, mounts the library and provisions TV access. Wolf streams video and presents virtual input. Moonlight keeps hardware decoding on the Pi. Keep the existing paired Retro games app accessible during rollout. Build the first direct-launch path for GBA before adding other consoles.

## TV API

iglo-games serves the TV API over HTTPS with an Iglo-OS CA trusted by the TV, either directly or through an Iglo-OS managed reverse proxy. Start with a separately provisioned per-TV bearer restricted to this API. Pairing UX and automatic provisioning can follow. Keep Manager administrator credentials, host paths and the Wolf control socket out of the TV API. Use the existing Iglo-OS catalog and cover resolver as migration inputs. Settle ownership of the shared scanner and artwork code in iglo-games before enabling a second implementation in production.

Use base path `/api/gaming/tv/v1`. List systems with `GET /systems`, returning `{"systems":[{"id":"gba","label":"Game Boy Advance","count":24}]}`. Browse and search with `GET /games?system=gba&q=emerald&cursor=...`, returning `{"games":[{"id":"opaque","system_id":"gba","title":"Pokémon Emerald","has_cover":true}],"next_cursor":"opaque"}`. An omitted system searches across consoles and an omitted query browses. Sort consistently, bound result size and keep IDs stable across refresh. Fetch one cover with `GET /games/{id}/cover`. A missing cover returns 404.

### Categories and versions

Use the same bearer and an empty body for these GET requests.
Without the new parameters, `/games` still lists individual files and accepts its existing cursors.
The counts on `/systems` stay unchanged.

* `GET /systems/gba/categories` returns `{"categories":[{"id":"all","label":"All games","count":1}]}`.
  Counts are groups. All games excludes extras. Genres with fewer than seven games join a larger neighbour or Other games.
  With fewer than two large genres, only All games and any Japan only or Extras row with at least seven games appear.
* `GET /games?grouped=1&system=gba&category=all&q=pebble` returns one entry per matching group.
  For example, `{"grouped":true,"games":[{"id":"file1","system_id":"gba","title":"Sky Pebble","full_title":"Sky Pebble (USA)","has_cover":false,"versions":2,"version":"USA","category":"other"}],"next_cursor":""}`.
  A category requires a system. Without a category, browsing excludes extras and search includes them.
  Search matches file names without extensions and alternative titles. Repeat all filters with the cursor for the next 48 games.
  Restart on 400 `invalid_cursor` after a change to the grouping or query.
* `GET /games/file1/versions` accepts any file ID in the group. It returns up to 100 versions.
  Each entry has the usual file fields plus `version` and `default`.
  The default comes first. Extras come last. Multiple discs count as one version.
  Clients must not expect the requested file ID in the reply.
  It may refer to a second disc or a version beyond the first 100.
* `GET /random?system=gba&category=all` returns a grouped entry under `game`.
  Omit both filters to choose across consoles. Only `category=extras` can pick an extra.

Unknown filters return 400 `invalid_request`. Unknown path IDs return 404 `system_missing` or `game_missing`.
An empty random selection returns 404 `game_missing`.
The group uses the default file ID. Launch the chosen file ID to keep its saves and checkpoints separate.
The versions reply includes `start`, the file ID to offer first, and `saves`, either `known` or `unknown`.
With known saves, each version can include `save_at`, `event_save_at` and `checkpoint_at`.
Times use UTC as in `created_at`. The checkpoint time is the newest across both save types.
Only the emulator’s own `.srm` in its configured folder counts as an in-game or event save.
Ignore blank files and freshly formatted Nintendo 64 controller paks.
A running game can have newer progress in memory.
Use the newest in-game save, event save or manual checkpoint.
If none exists, use the newest automatic checkpoint. Equal times keep list order.
Undo checkpoints count as automatic. If no checkpoint exists, use the default.
Groups cut to 100 versions have unknown saves. A time over a day ahead also makes saves unknown.
If a read fails, the supervisor is old or the console lacks per-file saves, show that saves could not be read.
In that case the reply omits all times and falls back to the default.

A remembered choice takes priority in both cases. Its entry has `"chosen":true`.
Use `PUT /games/file2/version` with a listed version ID to remember it for this TV.
Use `DELETE /games/file2/version` to forget the group choice.
Both take the same bearer and an empty body. Success returns 204.
The supervisor keeps up to 256 chosen file IDs per device beside recent games, newest first.
A choice follows the selected file through regrouping. Ignore it if that file leaves the list.
Choosing a version changes no save. Launches, recent games, checkpoints and events still use the exact file ID.

The optional `-library-index` setting takes an absolute path to a [private index](scripts/library-index/README.md).
It reloads on SIGHUP. Without a usable index the service groups equal titles within a console.
It derives versions, Japan only and Extras from file names.
Index version 1 uses `{"version":1,"systems":{"gba":{"files":{"Sky Pebble (USA).gba":{"g":"p1","t":"Sky Pebble","c":"puzzle","l":"USA","n":["Rock Cloud"]}}}}}`.
Use the exact file name up to 255 bytes. Group keys, titles, version labels and alternative names allow 512 bytes each.
Use nonblank UTF-8 strings without control characters.
Category IDs are `platform`, `action`, `adventure`, `roleplaying`, `shooting`, `fighting`, `racing`, `sports`, `puzzle`, `strategy`, `other`, `japan` and `extras`.
The `all` filter is reserved for browsing.

### Launches

Prepare a game with `POST /launches` and JSON `{"game_id":"opaque","request_id":"client-generated"}`. On success return `{"id":"launch-id","app":"Iglo game session"}`. Use `DELETE /launches/{id}` to release this device's unused request when launch fails or is cancelled. It must not kill a running game. Use stable non-secret error codes for offline host, busy session, missing game, unsupported console and missing core. A running session remains protected from a second writer.

The host launcher resolves the game ID against the library and invokes a fixed emulator command with typed arguments. Design the claim and stream lifecycle against the pinned Wolf build. A prepared launch must be short-lived, idempotent on retry, tied to the paired TV and claimable only once. The existing app, saves and profile remain usable. Verify a clean launch and exit on Wolf before making the TV flow the default.

## Implementation and verification

1. Implement the native catalog UI against a typed provider and a fixture. Verify console browsing, live search, empty views, Back and focus restoration with the browser display and unit tests.
2. Implement the HTTPS provider client and configure it without requiring changes to existing TV setups. Test request encoding, authentication, cancellation, server errors and missing artwork against a fake server.
3. Start the iglo-games service in an isolated local draft. Implement the scoped game API and a testable GBA launch lifecycle. Verify the pinned Wolf runner and session ownership. Create an Iglo-OS integration plan for install, updates, logs, backups and provisioning. Keep ROM files read-only and preserve the current RetroArch profile and controller mappings.
4. Integrate and test on the Pi with the 8BitDo. Check browsing and search from the couch, launch, sound, input, Plus and Minus, return focus and save persistence after relaunch. Check Moonlight frame pacing, decode and network statistics, and Wolf hardware encoding before considering any streaming-client work.

## Rollout

Keep the existing installation and pairing during development. For the first TV trial, start Gaming in Manager and provision the test Pi with `games.url`, `games.ca_file` and a private `games.token_file`. Keep `games.host` as the existing Wolf streaming address. Add a dedicated install or update flow in Iglo-OS after the runner is proven. When enabling the split for real installs, pick a single catalog implementation and have Manager reuse it or its shared package. Keep layout and input independent of whether the service is hosted beside Wolf or behind the Manager.

Return JSON errors with a stable `error` field. Coordinate `host_offline`, `session_busy`, `game_missing`, `unsupported_console` and `core_missing` across repos. Show an actionable state when the configured service is offline and keep the existing Retro games route available as a fallback. Avoid asking devices to pair with Wolf again just because the game catalog changes.

For the TV acceptance run, start one GBA game, create an in-game save, exit with Plus and Minus, check that the stream ends and the selected tile still has focus, then relaunch and load the save. Repeat from a typed search and a scrolled console list. Verify Back from the grid and search without launching a stream. On a longer play run, record the Pi decoder and network timings, dropped frames and the active hardware encoder in Wolf. Check that the browsing UI remains fast with a large catalog separately from streaming performance.
