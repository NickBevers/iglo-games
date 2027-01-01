# Wolf controller profiles

Checked on 2026-12-21 with Wolf facb8e0, RetroArch 1.22.2, Mupen64Plus
Next 8623e490 and Dolphin 2609. These bindings assume one Wolf Xbox
virtual pad and the tested 8BitDo Ultimate 2C client. The event codes
in the VM were 304, 305, 307, 308, 310, 311, 314, 315, 316, 317 and 318.
Axis codes were 0 through 5, 16 and 17.

Copy the N64 remap into the isolated RetroArch home under
`config/remaps/Mupen64Plus-Next/`. The N64 core reads RetroPad B as
A and RetroPad Y as B. The tested pad profile maps physical A and B
directly to RetroPad A and B. This remap sends A to B, B to Y, and
Y to A. It leaves GB, GBC and GBA alone.

For SNES, copy `Snes9x.rmp` to `config/remaps/Snes9x/`.
For NES, copy `nes.rmp` to `config/remaps/FCEUmm/`.

For Famicom Disk System, copy `fds.rmp` to `config/remaps/FCEUmm/`.
RetroArch 1.22.2 uses the parent directory name `fds`. A game remap
takes priority, so check for conflicting files. Bottom gives A, left
and right give B. Press R2 to eject, L2 to advance one side and R2 to
insert. The shoulders send no game input.

Checked on 2027-01-01 against RetroArch 1.22.2 `configuration.c` and
`input/input_driver.c` and FCEUmm `dac51b8e48af` in `libretro.c`.
The trigger axes replace their original inputs with RetroPad L and R
(10 and 11). The core receives no L2 for palette switching or R2 for
coin insertion. Select and Start still exit. Holding Select and then
pressing the right shoulder still opens the project menu.

Copy the two INI files into the private `.config/dolphin-emu/`
directory. The controller and the hotkey reader both select the
Wolf evdev pad. Plus and Minus together send Stop. For unattended
batch exit set `ConfirmStop = False` in the Interface section of
Dolphin.ini. For the isolated Xwayland display set
`BackgroundInput = True` in Input and `HotkeysRequireFocus = False`
in General. Do not apply these focus settings to a desktop session.

For Nintendo 3DS, copy `Azahar.rmp` to `config/remaps/Azahar/`.
Checked on 2027-01-01 against Azahar 2127.1.1 `citra_libretro.cpp`
and RetroArch 1.22.2. Azahar reads RetroPad buttons directly. The
Wolf pad already gives A and B by letter. The remap swaps X and Y so
that they follow the letters too. Remove conflicting game or folder
remaps. The runner selects pointer input on the right
stick. R3 touches and L3 swaps screens. The core also binds L3 to Home.
