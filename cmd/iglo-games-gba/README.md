# Local GBA trial

Only a trusted operator may set these flags. Run as the emulator user inside an isolated test environment with no service credentials. The child inherits the environment. This command has no Wolf or HTTP connection.

Use a separate home and copy the RetroArch configuration and controller mappings to it. Confirm that `.config/retroarch/retroarch.cfg` and any overrides point to the test BIOS, saves and states. Check absolute paths in copied files. Keep the same home and writable save directories across launches. Never mount live saves for this trial.

Mount a stable read only library. Freeze changes at the source for the whole run. The runner rejects links in the catalog path. RetroArch reopens the file by name to preserve its extension and save name. A writable source could replace the file between those steps.

Example paths inside a test container follow. Check the actual binary, core and profile paths before use.

```sh
iglo-games-gba -retroarch /usr/bin/retroarch \
  -core /test/cores/mgba_libretro.so -profile /test/home \
  -library /library -rom 'roms/gba/Test Game.gba'
```

The runner takes an exclusive flock on `.iglo-games.lock` in the home and passes the descriptor to the child. Keep the lock file in place. The existing ES-DE entry point does not take this lock. Both paths must use the same lock before they can share a profile.

Test Plus and Minus, then relaunch and load a save. Test SIGTERM separately. The runner forwards SIGTERM and waits up to ten seconds before forcing exit. Check that the actual build flushes saves. The automated test uses a fake emulator. The command flags follow [RetroArch v1.21.0](https://github.com/libretro/RetroArch/blob/v1.21.0/retroarch.c). Verify the pinned image before integration.
