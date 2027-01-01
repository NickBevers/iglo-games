# Game menu

The runner shows the menu in RetroArch sessions with checkpoints enabled. On Nintendo 3DS, patched RetroArch offers only Resume and Quit game. Other sessions without checkpoints have no menu.

Hold Select for at least 100 ms. Keep holding it and hold the right shoulder button for 150 ms. Release both buttons. Move with the direction pad or left stick. Hold a direction to repeat it. The bottom face button chooses. The right face button goes back.

* Resume closes the menu. Back on the first screen does the same.
* Save checkpoint starts on Save. Choose it to use the local time. Type a name to replace the time. The keyboard allows 40 characters.
* Load checkpoint lists the current save only, newest first. Times are local to the runner. Unnamed entries show Auto. Loading restores the game and its battery save. Cancel has focus first. A successful load closes the menu.
* Quit game asks first. Cancel has focus first. Confirming uses the normal runner shutdown.

## Input and pause

The runner scans Linux input devices once a second. A pad must advertise Select and the right shoulder. The runner samples every 8 ms. It reads queued key events to catch short taps. After SYN_DROPPED it uses the sampled state.

The game sees the initial presses. The runner pauses the game and shows the menu. It waits for all buttons, sticks, triggers and hats to rest before taking the pad with `EVIOCGRAB`. This lets the game see the releases. It checks twice before taking or releasing the pad. It uses the larger of the reported flat value and one eighth of the axis range. Sticks rest near the middle. Triggers rest near the minimum. A stick at half deflection or more counts as held. So does a trigger at half its range or more. Below these limits, a worn axis can settle with all buttons up. It must stay within 1/16 of its full range from its starting value for two seconds. Slow drift can extend the wait to four seconds. The menu ignores the worn stick until it leaves that band. A stick held still between a quarter and half deflection looks the same as a worn one. The game can keep that value until the stick moves again. A stick that rests at half deflection or beyond keeps the menu waiting.

The runner ignores menu actions for the first 500 ms. It drops queued input after a session call or a press that takes more than 100 ms. It samples the pad again and ignores input for another 500 ms. Release held buttons before using them again.

If the pad disappears, the menu stays open and the game stays paused. This includes a disconnect after loading a checkpoint before releasing the button. Choosing Resume still resumes play if the pad disappears. The next compatible pad takes over at rest. No chord is needed. The TV can still pause, request resume, load or quit.

The menu runs in its own goroutine. Only session requests enter the runner queue. The menu holds no lock while waiting for input. A TV resume leaves the game paused while the menu is open. Resume, Back from the first screen and a successful menu load release both pauses on close. A TV load preserves the pause. The minute timer skips paused play. A panic closes the window, releases the pad and drops the menu pause. The runner logs the failure and disables the menu for that session.

## Deployment

The game image sets `TZ` to `Europe/London`. Set `TZ` in the Wolf app entry to the player's own IANA time zone. Restart the session. The runner embeds the Go time zone database. Check the default checkpoint name and list times against the local clock.

## Wolf facb8e0 and Linux evdev 1.0.1

Checked 2026-12-30. Wolf creates Xbox, DualSense and Switch pads in `src/moonlight-server/control/input_handler.cpp:109`, `:125` and `:155`. It publishes device events at `:194` and `:648`. Lines 669 through 681 pass the button mask and sticks to Inputtino. Wolf uses Start, Up and the right shoulder for its own shortcut.

Moonlight sends buttons by position. Wolf defines the flags in `src/moonlight-protocol/moonlight/control.hpp:72` through line 99. Wolf pins Inputtino fd136cf in `src/core/CMakeLists.txt:55`. See `joypad_nintendo.cpp:148`. The runner reads the vendor from `EVIOCGID`.

| Control | Wolf flag | Xbox and DualSense | Switch (0x057e) |
| --- | --- | --- | --- |
| Select | BACK 0x0020 | BTN_SELECT 0x13a | BTN_SELECT 0x13a |
| Right shoulder | RIGHT_BUTTON 0x0200 | BTN_TR 0x137 | BTN_TR 0x137 |
| Bottom (Choose) | A 0x1000 | BTN_SOUTH 0x130 | BTN_EAST 0x131 |
| Right (Back) | B 0x2000 | BTN_EAST 0x131 | BTN_SOUTH 0x130 |

DualSense uses the same codes as Xbox through the kernel driver. We have not run it. The left stick uses ABS_X and ABS_Y. The menu accepts both ABS_HAT0 axes and direction buttons.

## Display

Wayland core v1 and wlr layer shell v1 on Sway 1.9, checked 2026-12-30. The runner connects to the game display. A missing display or layer shell disables the menu and logs the reason. The overlay has no keyboard focus and an empty input region. Each output size change gets a new frame. A closed layer or lost connection closes the menu. The next opening uses a new connection.

Linux uses memfd for each frame. This avoids the size limit of `/dev/shm` at 4K. The shared buffer uses premultiplied ARGB8888. Every pixel has alpha below 255. The runner never sets an opaque region. Sway can stop frame callbacks to a fully covered game. RetroArch then stops processing commands.

## Checks

Build with Go 1.26 or newer. To inspect the screens, set `IGLO_MENU_FRAMES` to an output directory and run `go test -count=1 -run TestFrames ./internal/gamemenu`. This writes transparent PNG files at 1920 by 1080 and 1280 by 720.

For a host test, use a copied profile. Check the button codes and release order. Open the menu over a moving game. Save, load and resume. Repeat with a TV pause. Unplug the pad while the menu is open. Check that the game stays paused. Connect a pad and select Resume without using the chord. Check that the game runs again.
