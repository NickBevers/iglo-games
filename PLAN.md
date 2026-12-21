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
