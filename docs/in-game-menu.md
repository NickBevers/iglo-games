# Game menu

The runner shows the menu in RetroArch sessions with checkpoints enabled. GameCube and sessions without checkpoints run as before.

Hold Select for at least 100 ms. Keep holding it and hold the right shoulder button for 150 ms. Release both buttons. Move with the direction pad or left stick. Hold a direction to repeat it. The bottom face button chooses. The right face button goes back.

* Resume closes the menu. Back on the first screen does the same.
* Save checkpoint starts on Save. Choose it to use the local time. Type a name to replace the time. The keyboard allows 40 characters.
* Load checkpoint lists the current save only, newest first. Times are local to the runner. Unnamed entries show Auto. Loading restores the game and its battery save. Cancel has focus first. A successful load closes the menu.
* Quit game asks first. Cancel has focus first. Confirming uses the normal runner shutdown.

## Input and pause

The runner scans the existing Linux input devices once a second. It samples button and axis state every 8 ms. A pad must advertise both Select and the right shoulder. A missing pad is logged once. A pad can join later.

The game sees the initial presses. The runner pauses through the session and shows the menu. It waits for release before taking the opening pad with `EVIOCGRAB`. This lets the game see the releases too. Menu actions are ignored for 500 ms after opening. Closing waits for release again. The runner releases the pad, hides the menu and releases its pause. Closing the descriptor also drops the grab. Losing the pad or failing to grab it closes the menu.

The menu has its own goroutine. Only session requests enter the runner queue. The menu holds no lock while waiting for input. A TV pause survives closing the menu. A TV resume during the menu takes effect on close. A load from either side keeps the game paused. The minute timer still checks the game and skips paused play.

## Wolf facb8e0 and Linux evdev 1.0.1

Checked 2026-12-30. Wolf creates Xbox, DualSense and Switch pads in `src/moonlight-server/control/input_handler.cpp:109`, `:125` and `:155`. It publishes device events at `:194` and `:648`. Lines 669 through 681 pass the button mask and sticks to Inputtino. Wolf uses Start, Up and the right shoulder for its own shortcut.

Wolf defines the Xbox layout in `src/moonlight-protocol/moonlight/control.hpp:72` through line 99. The menu uses the corresponding Linux gamepad positions.

| Control | Wolf flag | Linux code |
| --- | --- | --- |
| Select | BACK 0x0020 | BTN_SELECT 0x13a |
| Right shoulder | RIGHT_BUTTON 0x0200 | BTN_TR 0x137 |
| Bottom | A 0x1000 | BTN_SOUTH 0x130 |
| Right | B 0x2000 | BTN_EAST 0x131 |

Wolf pins Inputtino fd136cf in `src/core/CMakeLists.txt:55`. The Wolf checkout omits its implementation. The test at `tests/platforms/linux/inputtino.cpp:333` leaves button presses untested. The final device mapping still needs a live check. The runner reads the left stick on ABS_X and ABS_Y. It accepts both ABS_HAT0 axes and direction buttons.

## Display

Wayland core v1 and wlr layer shell v1 on Sway 1.9, checked 2026-12-30. The runner connects to the game display. A missing display or layer shell disables the menu and logs the reason. The overlay has no keyboard focus and an empty input region. Each output size change gets a new frame. A closed layer or lost connection closes the menu. The next opening uses a new connection.

The shared buffer uses premultiplied ARGB8888. Every pixel has alpha below 255. The runner never sets an opaque region. Sway can stop frame callbacks to a fully covered game. RetroArch then stops processing commands.

## Checks

Build with Go 1.26 or newer. To inspect the screens, set `IGLO_MENU_FRAMES` to an output directory and run `go test -count=1 -run TestFrames ./internal/gamemenu`. This writes transparent PNG files at 1920 by 1080 and 1280 by 720.

For a host test, use a copied profile. Check the button codes and release order. Open the menu over a moving game. Save, load and resume. Repeat with a TV pause. Unplug the pad while the menu is open. Check that the game resumes when no TV pause remains.
