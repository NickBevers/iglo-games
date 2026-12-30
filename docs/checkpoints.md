# Checkpoints

The brokered TV API uses `/api/gaming/tv/v1`. Use the paired device and the launch ID returned by the host. GameCube has no checkpoints.

* `GET /games/{id}/checkpoints` returns `{"checkpoints":[]}` or a list with the newest first. Each item has `id`, `kind`, `name`, `created_at` in UTC RFC3339 and `compatible`. Compatibility means the core hash matches.
* `DELETE /games/{id}/checkpoints/{cid}` returns 204. Listing and deletion also work outside play.
* `POST /launches` accepts `checkpoint_id` with `auto_save` set to true. Use the same checkpoint on retries.
* `POST /launches/{id}/checkpoints` saves now. An optional body gives a name, such as `{"name":"Before the race"}`. It returns 201 and one item.
* `POST /launches/{id}/checkpoint-load` takes `checkpoint_id` and returns 204. A load restores the game and its battery save. RetroArch writes changed battery memory to the live `.srm` within ten seconds. It can overwrite that file during play.
* `POST /launches/{id}/pause` returns 200 and `{"paused":true}` by default. Send `{"paused":false}` to request resume. The reply reports the actual pause state. Older peers omit the state. In that case the route echoes the request.

Live controls require `auto_save`. Bodies are limited to 2048 bytes. Names allow 40 characters and 120 bytes after trimming. Control characters are refused.

The profile stores state and JSON under `checkpoints/<game>/<id>` with extensions `.state` and `.json`. A state can use up to 512 MiB. Each game keeps up to 50 manual saves, the latest 10 automatic saves and one per hour for a day.

During play the runner saves an undo checkpoint before each load. It skips this step only if the game has stayed paused since the last load. If the undo save fails, the runner refuses the load. Each game keeps its latest 10 undo checkpoints separately. The store records them as `undo`. The TV API reports them as `auto`. The main save and the event save have separate histories.

The [game menu](in-game-menu.md) uses the same session and save history. The TV and the menu can each hold a pause. A TV resume releases the TV pause. The game stays paused while the menu is open. Resume, Back from the first screen and a successful menu load release both pauses. A TV load keeps the current pause.

Checkpoint sessions set `pause_nonactive` to `false`. They set `input_pause_toggle`, `input_pause_toggle_btn`, `input_pause_toggle_axis` and `input_pause_toggle_mbtn` to `nul`. This disables focus loss and hotkey pauses. A pause outside `SetPaused` can cause the next load to skip its undo checkpoint. See RetroArch 1.22.2, checked 2026-12-30, `configuration.c:354`, `:1770`, `:5088`, `:6670`, `:6676`, `:6741` and `:6830`.

The runner reserves slot 1000 for loads. The RetroArch menu can reach slots 0 through 999. The runner leaves those slots alone. RetroArch reads the file after it replies. The runner keeps it until the next load or emulator exit. Sessions without a load leave slot 1000 alone.

Before loading, the runner copies the live `.srm` to `checkpoints/<game>/backups`. Only RetroArch writes the live file. The runner skips identical consecutive copies. It keeps the latest 50 first copies from sessions and the latest 10 other copies. If the file keeps changing during a copy, the load fails. If the file stays empty through all retries, the runner logs it once per session and continues the load. It keeps all existing copies and stores no empty file.

Saves, copies and loads must leave 2 GiB free on the profile file system plus the size of the last state. If space runs low, the runner logs the missed minute save once. Play continues.

Errors use `{"error":"code"}`.

* 400 `invalid_request`, `invalid_name`
* 404 `game_missing`, `launch_missing`, `checkpoint_missing`
* 409 `core_mismatch`, `checkpoint_limit`, `session_busy`
* 422 `checkpoints_unavailable`
* 503 `host_offline`
* 507 `disk_full`

## Deployment

Stop all games. Replace the catalog (`iglo-games`), the supervisor and the seed's `iglo-games-gba` in one step. The supervisor needs exactly one paired TV. Old and new pause replies do not mix. An old supervisor loses the control stream after a pause with a new runner. The old and new versions use incompatible launch messages when `auto_save` is enabled.
