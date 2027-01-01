# Iglo Games

Local draft. Go 1.25 or newer. The HTTPS server supports the TV catalog. The GBA launch model runs only in tests. A valid GBA launch on the server returns HTTP 503 with `{"error":"host_offline"}`. No emulator or Wolf calls are enabled.

## Run locally

Use a read only Games share with `roms` and optional `covers` folders. Put a TLS certificate that covers the listen host and its private key outside this directory. Give the TV its issuing CA. For the server, supply a private 0600 JSON file that maps device names to unique bearer strings. Generate each token from 32 random bytes with URL safe base64. Give each TV only its own token in a private file. Never pass token values on the command line.

```sh
go run ./cmd/iglo-games -library /data/games \
  -devices /run/iglo-games/devices.json \
  -cert /run/iglo-games/server.crt -key /run/iglo-games/server.key
```

The default address is 127.0.0.1:8443. Set `-listen` to an explicit address for a private test network. Restart to rotate credentials. Send SIGHUP to the service process to refresh the snapshot. A scan error preserves the previous snapshot. Restart after replacing the share mount.

Set `-library-index` to an absolute path to the optional [private index](scripts/library-index/README.md).
Use a regular file of at most 8 MiB. Symlinks and files writable by the group or others are refused.
The service reads the index at startup and on SIGHUP. It swaps the catalog and groups together.
The scanner skips unknown consoles. If it finds any, it logs one line per scan with the count and the first name in sorted order, in quotes. A bad index logs one warning without names or paths. Missing metadata falls back to file names.

See [PLAN.md](PLAN.md) for routes. Pages contain up to 48 games. Repeat the same system and query with the returned cursor. An empty cursor ends paging. Restart the query on `invalid_cursor`. Queries accept up to 512 bytes. Request IDs accept 1 to 128 URL unreserved ASCII characters. Only populated systems appear. The first 5000 entries per system after exclusions are indexed. IDs follow the exact folder and file name. Moving or renaming a file changes its ID.

Put PNG, JPEG or WebP covers in `covers/<system>`. The server matches the full game name without the extension. It ignores case and extra spaces only for a unique match. It keeps region and edition tags. No external lookup runs.

Local images can be up to 10 MiB and 16 million pixels, with at most 16384 pixels per side. The server uses the BSD licensed `golang.org/x/image` package for WebP decoding and scaling. For images above 2 MiB or 8 million pixels it serves a PNG up to 640 pixels per side to stay within the TV limits. It leaves the original intact.

The test model holds one reservation for 30 seconds. A retry of an active request returns its launch. It rejects reused request IDs for five minutes after preparation. Cancellation never ends a running game. The model loses all state on restart. The host must reconcile live runners before accepting any requests. [WOLF.md](WOLF.md) covers the open requirements.

```sh
gofmt -l .
go test -race ./...
go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./...
```

## SNES, NES and Famicom Disk System on the direct host

Stop all games. Replace the catalog, the supervisor and the seed's `iglo-games-gba` together. See [Deployment](docs/checkpoints.md#deployment). Only then install the new library index.

Use the private seed at `/var/lib/iglo-direct/<seed>`. Install each Linux libretro build as a regular file owned by root with mode `0644`. Check the owner and mode of each core before the first launch. A wrong owner or write access for the group or others blocks launches on all consoles. Both cores are optional. A missing core returns HTTP 422 with `core_missing` before reservation.

| Console | Library folder and extension | File under the seed | Source revision | Licence |
| --- | --- | --- | --- | --- |
| SNES | `roms/snes/` with `.sfc` | `cores/snes9x_libretro.so` | `libretro/snes9x` at `af870e0e46e02c64818d02db221040cc06d4aafc` | Snes9x. No commercial use. |
| NES | `roms/nes/` with `.nes` | `cores/fceumm_libretro.so` | `libretro/libretro-fceumm` at `dac51b8e48afffb0532190972b94e4a5aea7d6f1` | GPL version 2 or later |
| Famicom Disk System | `roms/fds/` with `.fds` | `cores/fceumm_libretro.so` | Same build as NES | GPL version 2 or later |

Keep `bios/fds/disksys.rom` in the library as a regular file that everyone can read, in folders that everyone can open. It must contain 8192 bytes with MD5 `ca30b50f880eb660a320674ed365ef7a`. A missing or invalid BIOS returns HTTP 422 with `fds_bios_missing_or_invalid` before reservation. For FDS the supervisor adds a read only bind of `/data/games/bios/fds` beside the ROM bind. RetroArch uses `/library/bios/fds` as its system directory. The runner makes no BIOS copy.

FDS uses `saves/fds/FCEUmm/<name>.srm` and supports checkpoints. Event saves are unavailable. FCEUmm writes the full disk without its optional 16 byte header. An identical image has no save time and produces no battery backup. Keep the original file stable. Checkpoints store the disk as its difference from that file, so replacing it also breaks older checkpoints.

The catalog page itself reads no disks. For each version with a battery file, the times lookup reads up to 16 bytes plus twice the disk payload, stopping at the first difference. Eight sides of 65500 bytes cost at most 1,048,016 bytes per file, about 48 MiB for 48 files or 100 MiB for a full 100 version request. Missing batteries require no disk image reads.

Record the SHA256 of each installed file. Checkpoints require the same binary hash. For checkpoints, pause and the menu, keep the [patched RetroArch](scripts/direct/retroarch/README.md) at `cores/retroarch` and enable checkpoints at launch.

Change remaps only when no game is running. RetroArch writes the active remap on exit. Copy the files from `scripts/lab/controllers/` into the player profile under `.config/retroarch/config/remaps/`.

* Put `Snes9x.rmp` at `Snes9x/Snes9x.rmp`. The bottom, right, left and top buttons give B, A, Y and X.
* Put `nes.rmp` at `FCEUmm/nes.rmp`. Bottom gives A. Left and right give B.
* Put `fds.rmp` at `FCEUmm/fds.rmp`. The face buttons match NES. Press R2 to eject, L2 to select the next side and R2 to insert. Keep this remap installed to prevent accidental disk changes with the shoulders.

The owner can switch to letter layout by removing the NES remap and replacing the SNES remap with these two lines. Leave the shared pad file alone.

```ini
input_player1_btn_y = "9"
input_player1_btn_x = "1"
```

Check both layouts on the host. Test a battery game and a game without a battery. Some SNES games without a battery, including some SuperFX games, still write a save file. They can show a save time. Pause, open the menu, save a checkpoint, load it and undo. Quit and verify the battery save on a normal launch.

## Nintendo 3DS on the direct host

Update the catalog, supervisor and runner together. Put decrypted `.3ds` files in `roms/3ds` and matching covers in `covers/3ds`. The private index uses `no-intro-Nintendo_-_Nintendo_3DS.dat`.

Use the patched RetroArch 1.22.2 at `cores/retroarch`. Install the optional Azahar 2127.1.1 core at `cores/azahar_libretro.so` in the private seed, owned by root with mode `0644`. A missing core returns `core_missing` before reservation. Check both SHA256 values.

| File | SHA256 |
| --- | --- |
| `azahar-libretro-linux-x86_64-2127.1.1.zip` | `f04dd1dacaeed833bff0c97b29a2bc92a31b66b740e04cf0c55c432cd5fdc020` |
| `azahar_libretro.so` | `ef6d734c7979322a1fd677a4b47bebaa7504d83ce3c412932a84ed6ea7da806c` |

Each launch uses OpenGL at 3x, `large_screen` with proportion `2.00` and English only. The runner supplies a temporary options file. Changes during play last for that run.

With games stopped, copy [Azahar.rmp](scripts/lab/controllers/Azahar.rmp) to `.config/retroarch/config/remaps/Azahar/Azahar.rmp` in the player profile. A, B, X and Y follow the letters on an Xbox pad, because games name them on screen. So A is the bottom button. The left stick moves the Circle Pad. The D-pad stays separate. Move the pointer with the right stick and press R3 to touch. This disables the C-stick. L3 swaps screens. L2 and R2 give ZL and ZR.

Save in the game and wait for it to finish. Hold Select and press Start to quit. Back up the entire `saves/3ds/<game ID>/Azahar/` folder in the player profile. After a restore, give the whole folder back to the user of the runner (UID 1000). Otherwise the game can lose a save without a message. Each file has its own virtual SD card and NAND. Renaming a ROM changes its ID. Move its folder to the new ID to keep progress.

Hold Select and the right shoulder button to open the menu on patched RetroArch. It offers only Resume and Quit game.

There are no save times, battery backups, event saves, checkpoints or undo. A TV request for automatic checkpoints starts a plain game. On the host, verify a fresh save after both a normal quit and a supervisor stop.
