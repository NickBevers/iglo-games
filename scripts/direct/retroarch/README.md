# RetroArch checkpoints

The direct launcher ships RetroArch 1.22.2. That version's `SAVE_STATE` command writes to the selected manual slot. The pinned patch adds a separate save command for Iglo. It accepts the command on the emulator's inherited stdin only. The runner sends the command every minute during play and on request. During play each load requires an undo checkpoint unless the game has stayed paused since the previous load. Loads use reserved slot 1000. The menu reaches slot 999. The runner leaves slots 0 through 999 alone. Only sessions that load a checkpoint clear the reserved file. RetroArch writes changed battery memory to the live `.srm` within ten seconds. A normal launch still starts fresh.

The staging file uses the native core's usual state path with the suffix `.iglo-auto`, for example `Game.state.iglo-auto`. A successful asynchronous save publishes the new file by renaming a sibling staging file. An interrupted or failed write leaves the previous file intact. The runner stores each checkpoint separately in the profile. See the [checkpoint API](../../../docs/checkpoints.md). Reusing the current core and the same game revision is required for restoration.

## Build and stage

Build in a disposable Ubuntu 25.04 environment matching the deployed ES-DE image. Use the same architecture and GL, PulseAudio and udev support as the Gaming guest. Get the [RetroArch v1.22.2 source archive](https://codeload.github.com/libretro/RetroArch/tar.gz/refs/tags/v1.22.2), then run the following command. The script checks the pinned archive hash before applying the patch.

```sh
./build.sh RetroArch-1.22.2.tar.gz iglo-checkpoints-v1.22.2.patch /tmp/build/retroarch
```

Check dynamic library compatibility in a fresh container made from the deployed image. Confirm `retroarch --features` reports `Iglo checkpoint stdin v1`. Stage the resulting binary as a trusted file with write access disabled and keep its executable name `retroarch` for the launcher's orderly host shutdown. Pass the fixed binary path in `runner.Config.CheckpointRetroArch`. Only RetroArch sessions with checkpoints enabled choose that binary. A stock binary remains available when setup fails unless the launch requests a checkpoint. Dolphin remains separate.

## Restore a checkpoint explicitly

1. Stop the game cleanly and verify the host profile lock is released. Copy the entire player profile to an isolated profile so the test cannot change the active battery save.
2. Locate the desired `.state` under `checkpoints/<game>` in the copied profile and copy it to a new temporary directory as `<ROM stem>.state`. Keep the original file and numbered slots.
3. Launch the same game and libretro core with the isolated profile and append this configuration. Replace the directory with the temporary directory from step 2. Run the test without periodic checkpoints. The game should boot to its normal title screen.

   ```ini
   savestate_directory = "/absolute/path/to/temporary"
   sort_savestates_enable = "false"
   sort_savestates_by_content_enable = "false"
   savestate_auto_load = "false"
   ```
4. Open the RetroArch Quick Menu, select state slot 0 in the temporary directory, then choose Load State. The dedicated temporary path prevents overwriting an existing manual slot. Verify the resumed state and make a normal game save when desired. Promoting it back to the real profile is a separate operation.

## Verification

Run the runner tests with `go test -race ./internal/runner`. The runner tests cover the private command pipe, session settings and fallback to the stock binary. Confirm cancellation still allows a real emulator to flush its battery saves. After each build, also run the test below on Linux with the new binary and the deployed mGBA core. The other tests use a stand-in for RetroArch and can't show that the real one survives a command.

```sh
IGLO_REAL_RETROARCH=/tmp/build/retroarch IGLO_REAL_MGBA=/test/cores/mgba_libretro.so go test -count=1 -run TestRealRetroArch ./internal/runner
```

Then test with a disposable stream and save directory. Compare an enabled and disabled minute, reopen the game, and explicitly restore the checkpoint. Measure frame pacing during a checkpoint on the real host image before turning the option on for a player profile.
