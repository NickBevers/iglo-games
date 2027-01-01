# Local emulator trials

Only a trusted operator may set these flags. Run as the emulator user inside an isolated test environment with no service credentials. The child inherits the environment. The command accepts either a local path with `-rom` or one selection from a private Unix socket with `-claim`. A TV can request a game ID. It cannot supply any of these flags.

Use a separate home and copy the RetroArch configuration and controller mappings to it. Check absolute paths in copied files. Keep `savestate_auto_save` and `savestate_auto_load` off. Keep the same home and writable save directories across launches. Never mount live saves for this trial. GB and GBC share Gambatte. The runner passes a private temporary override to separate their saves and states by content folder. Check any older shared Gambatte saves before migrating a profile. No files are moved.

Mount a stable read only library. Freeze changes at the source for the whole run. The runner rejects links in the catalog path. Emulators reopen the file by name to preserve its extension and save name. A writable source could replace the file between those steps.

## Run one game

Keep the original single core GBA trial with `-core`.

```sh
iglo-games-gba -retroarch /usr/games/retroarch \
  -core /test/cores/mgba_libretro.so -profile /test/home \
  -library /library -rom 'roms/gba/Test Game.gba'
```

Use `-cores` for the whole catalog. Mount only trusted binaries in that directory. The command picks the core or the bundled Dolphin AppImage from the system and extension. It never runs the image shell launcher.

```sh
iglo-games-gba -retroarch /usr/games/retroarch \
  -cores /test/cores -profile /test/home \
  -library /library -rom 'roms/n64/Test Game.z64'
```

| Folder | Extensions | Runtime |
| --- | --- | --- |
| gb | .gb | gambatte_libretro.so |
| gbc | .gbc | gambatte_libretro.so |
| gba | .gba | mgba_libretro.so |
| nds | .nds .ids | melondsds_libretro.so |
| snes | .sfc | snes9x_libretro.so |
| nes | .nes | fceumm_libretro.so |
| 3ds | .3ds | azahar_libretro.so |
| fds | .fds | fceumm_libretro.so |
| n64 | .z64 .n64 .v64 .bin | mupen64plus_next_libretro.so |
| gc | .rvz | /Applications/dolphin-emu.AppImage |

Famicom Disk System requires the [verified BIOS](../../README.md#snes-nes-and-famicom-disk-system-on-the-direct-host) at `bios/fds/disksys.rom` under the library root. The runner passes its read only directory to RetroArch.

N64 also needs a cartridge header that Mupen accepts. The checks cannot establish whether the game boots.

## Runtime checked on 2026-12-21

The image was `ghcr.io/games-on-whales/es-de:edge@sha256:b718b0a0782a98c6f4a761bc43b2ac984d732f3e2f647ee4614c4986db6b194d`. It includes ES-DE 3.5.0 r52, [RetroArch 1.22.2](https://github.com/libretro/RetroArch/blob/v1.22.2/retroarch.c) and Dolphin 2609. Its ES-DE system list offers both Dolphin variants. This runner follows the bundled GameCube launcher and uses standalone Dolphin in batch mode. Supply a separate Dolphin controller profile.

For Dolphin, provide an Xwayland display and a writable temporary directory that permits execution. Set Docker `--shm-size=256m` or Wolf Docker `HostConfig.ShmSize` to `268435456`. The lab needed 66 MiB of shared memory to boot an original test disc. The default 64 MiB container exited during startup. Check actual boot and shutdown. A zero exit status from the AppImage alone cannot confirm a successful launch.

The image includes RetroArch core metadata. Supply the actual cores separately. The lab used the existing mGBA binary and built [Gambatte](https://github.com/libretro/gambatte-libretro/tree/7809bb68ee96c3e6c74e9d9c4c8bb09aa7c6801d) and [Mupen64Plus Next](https://github.com/libretro/mupen64plus-libretro-nx/tree/8623e490a8773fcb6c10f424cebbdb0ac44e88ea) with GCC 14.2 inside the pinned image. Both used `make platform=unix CC=gcc CXX=g++`. Mupen needs OpenGL. Check `ldd -r` with the toolchain removed before use.

## Shutdown and saves

The runner takes an exclusive flock on `.iglo-games.lock` in the home and passes the descriptor to the child. Keep the lock file in place. The existing ES-DE entry point does not take this lock. Both paths must use the same lock before they can share a profile.

Test the controller exit combination, then relaunch and load a save. Test SIGTERM separately. The runner forwards SIGTERM to RetroArch or the Dolphin process group and waits up to ten seconds before forcing the direct child to exit. Have the host check for remaining processes before it reuses a profile. Check that the actual build flushes saves. Automated Go tests use fake emulators.
