# Plan: in-game menu for checkpoints, and game events on saves

Goal: a controller chord during a game opens a menu inside the stream to save a named checkpoint or load one. An Iglo Home screen applies an event (Pokémon, Super Mario Advance 4, Animal Crossing) to a save between games. iglo-games on the Gaming host does the file work and draws the in-game menu.

## Where things stand
- The TV runs the native game browser from iglo-home `feat/native-retro-games`, not `main`. New TV work branches from it, in a fresh worktree, because Codex works in the checkout.
- iglo-home keeps reading the controller while Moonlight plays (`withMoonlight` in `internal/app/games.go` already watches for Home and Stop). So it can watch for a chord too.
- The runner writes a checkpoint every minute. The 12-28 rescue proved loading: copy the state into slot 0, then send `LOAD_STATE_SLOT 0` on RetroArch's stdin.
- `internal/pokemongift` in iglo-games can apply one event: the Azure Flute on a Platinum save, from the command line, with a backup and the admission lock.

## Part 1: checkpoint store and API (iglo-games, a new branch from `main`, which now holds the live TV code without the phone)
1. Store per game in the profile: `checkpoints/<game>/<id>.state` plus JSON with time, kind (auto or manual), name and core version.
2. Auto ring: keep the last 10 minute checkpoints and one per hour for a day. Manual ones stay until deleted, at most 50 per game.
3. Routes: `GET /games/{id}/checkpoints`, `POST /launches/{id}/checkpoints` (save now, optional name), `POST /launches/{id}/checkpoint-load` (load into the running game), `DELETE /games/{id}/checkpoints/{cid}`, and an optional `checkpoint_id` on `POST /launches`.
4. Pause and resume: `POST /launches/{id}/pause` sends RetroArch's pause command, so the game waits while the menu is open.
5. Safety: the runner never writes the `.srm`. Load through reserved slot 1000, which RetroArch's own menu can't reach, so the player's slot 0 is never touched. Refuse a checkpoint from another core version.
   Decided 2026-12-30: a load also brings back the in-game save from that checkpoint, so the game and its save always match. RetroArch 1.22.2 writes that save to the `.srm` within ten seconds, not only on quit. `block_sram_overwrite` stays off. Before every load the runner copies the `.srm`. The first copy of a session is never pruned by later loads. A load during play always saves a checkpoint of the current state first. These undo checkpoints have their own limit of ten, so they never push out minute checkpoints.

## Part 2: the game menu

6. Hold Select for 100 ms. Keep it down and hold R for 150 ms. The runner watches the pad. RetroArch sees the original presses and releases.
7. The runner pauses the game and shows a translucent menu in Sway. Moonlight keeps streaming. The runner takes the pad after all buttons come up. The first 500 ms of menu input are ignored.
8. Resume, Save checkpoint, Load checkpoint and Quit game use the current session. GameCube has no menu. See [the game menu](in-game-menu.md).
9. Test in Docker first. A live test needs separate approval and a copied profile.

## Part 3: events (iglo-games adapters, iglo-home screen)
Scope: Pokémon, Super Mario Advance 4 and Animal Crossing (GameCube). Other games are left out.
11. Event list per game: `GET /games/{id}/events` lists the events that have a checked adapter for that game and save format. Files come from the `Pokémon Event Distributions` folder on the Games disk, read only.
12. Apply: `POST /games/{id}/events/{eid}/preview` returns what changes and a digest. `POST .../apply` with that digest applies it. Both refuse while a session runs, through the admission lock.
12a. Decided 2026-12-30: events never change the main save. The first apply copies it to an event save and changes only that copy. Both can be started from the TV. Each has its own save states and checkpoints, so an event can't reach the main save through a checkpoint.
13. Every apply writes a backup first, and `GET /games/{id}/save-backups` plus a restore route undo it. It refuses a duplicate gift and an unknown save layout.
14. Adapters: first wrap the Platinum Azure Flute. Emerald (Gen III) events like the Eon, Aurora, Mystic and Old Sea Map tickets need their own adapter. Check the save layout and the event format against a pinned pokeemerald commit and the pinned EventsGallery files before writing it.
    Decided 2026-12-30: Aurora Ticket and Mystic Ticket first, from the English Emerald cards. The Old Sea Map followed the same day, from the English community card. The Eon Ticket is left out for now.
14a. Decided 2026-12-30: no save adapter. The US Virtual Console file already holds all 38 levels and shows them on a blank save. See `docs/game-tips.md`. The libretro mGBA core at 0756cfb0 can't scan cards. The text below is the original question.
    Super Mario Advance 4: the e-Reader level cards. First check what the pinned mGBA core can do with e-Reader card dumps. If it scans them, an event is "scan this card in the running game", sent through the runner, and the game writes its own save. Only if not, write a save adapter. Card dumps go in the events folder on the Games disk.
14b. Decided 2026-12-30: password tips only. The European game has no e-Reader terminal. The text below is the original question.
    Animal Crossing (GameCube): the e-Reader cards and items. Check what the Dolphin build we run supports for its e-Reader link first. Gifts that are passwords typed in game need nothing and are only listed as a tip. A save adapter for the GameCube memory card is the last option, checked against a pinned source.
15. TV screens (iglo-home, see its `docs/game-checkpoints-events.md`): a "Continue from" list when a game starts, and an Events entry on the game's page. Pick an event, see the preview, confirm, then a note that says where to collect it in game.

## Checks
16. Go tests: store, ring cleanup, save, load, pause, a missing file, a core mismatch, event preview and apply, a duplicate, a running session and restore.
17. iglo-home tests: chord detection with a fake clock, the menu on the image display, and a fake catalog for every route.
18. Live run on the TV: chord, save named, load it, resume, quit. Then check the runner did not write the `.srm`, and that the copy made before the load is there.
19. Events live run on a copy of the save first. Then on the real save only with your go.
20. Astra 6.3 builds, Opus reviews. PRs per repo. Deploy only on your go.

## Open questions
- Should Resume always save an auto checkpoint, so the last minute is never lost?
