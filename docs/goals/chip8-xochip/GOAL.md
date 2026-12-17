# Goal
The `chip8-cli` CHIP-8 / SUPER-CHIP emulator in this repo, played in a person's terminal over SSH, gains XO-CHIP, Octo's extension: games in four colours, 64 KB of memory, scrolling up, register ranges and programmable sound, so the XO-CHIP games of the Octojam contests play with the colours and settings they were written for. Every game and test ROM that plays today keeps playing exactly as it does.

## How a person uses it
- As today: `chip8-cli` opens the ROM list (title, platform, one line on how to play), arrow keys + Enter start a game, `chip8-cli roms/chickenScratch.ch8` starts one directly; Esc goes back to the list, Esc in the list or `q` quits and leaves the terminal as it was.
- XO-CHIP games are listed with platform `XO-CHIP` and drawn in colour: each half-block cell shows its two pixels in the game's own colours (24-bit terminal colour), on the game's background colour. A game that switches between 64x32 and 128x64 is redrawn at the new size, as today.
- The status line shows the game's keys, `P pause  Esc back/quit`, and a sound marker while the game's buzzer plays.
- `--platform xochip` runs any ROM as XO-CHIP (`chip8`, `schip` as today). A missing or invalid file gives a one-line error and exit code 1, never a panic.

## Success looks like
1. Nothing breaks: Br8kout, Danm8ku, Super Square and The Binding of COSMAC play as today, and every test ROM still shows its pass screen for CHIP-8 and SUPER-CHIP; every existing check keeps passing.
2. The test ROMs pass as XO-CHIP: 5-quirks with `3` (XO-CHIP) picked shows every line checked, and 8-scrolling shows every arrow inside its box for XO-CHIP lores (`4`) and XO-CHIP hires (`5`), matching the suite's pictures (`lores-scrolling.png`, `hires-scrolling.png`).
3. Chicken Scratch plays in colour: its title card shows (matches `title-card.png`), E starts it, W A S D move the chicken around the maze; the maze and chicken are drawn in the game's brown/orange palette on its background, as in `gameplay.gif`.
4. Skyward plays in colour: 1 starts it, A and D move Amy, W jumps (W again in mid-air jumps again), S throws a spear; the screen matches `skyward.png` in layout.
5. XO-CHIP sound is right: the spec's example (a pattern of two `00` bytes and two `FF` bytes repeated, at `pitch` 247) plays a 1756.25 Hz tone, measured from `--wav out.wav` within 1 %; a game's sound effects show the sound marker while they play.
6. Headless runs for checks, as today plus XO-CHIP: `chip8-cli --headless --frames N --screenshot out.ppm [--keys keys.txt] [--platform xochip] [--wav out.wav] ROM` writes the frame in the colours a person sees (PPM, 64x32 or 128x64) and, with `--wav`, the buzzer's output as a 16-bit mono WAV file, so every outcome above has a command that proves it without a terminal.

## Facts about the target
- **XO-CHIP instructions** (Octo's XO-ChipSpecification.md, REFERENCES.md): `5XY2` save VX..VY to memory at I and `5XY3` load them, in the order the registers are written (so `save v3 - v0` stores them reversed), without changing I; `FN75`/`FN85` save/restore V0..VN to 16 flag registers; `F000 NNNN` loads I with a 16-bit address (a 4-byte instruction: the skip instructions `EX9E`, `EXA1`, `3XNN`, `4XNN`, `5XY0`, `9XY0` skip all 4 bytes of it); `FN01` selects drawing planes by bitmask (1 = first, 2 = second, 3 = both; default 1); `F002` copies 16 bytes at I into the audio pattern buffer; `FX3A` sets the pitch register from VX; `00DN` scrolls the selected planes up N pixels (0-15).
- **Planes:** two bitplanes; plane 1 alone behaves exactly as CHIP-8/SUPER-CHIP. `clear`, `sprite` and every scroll act only on the selected planes. A sprite drawn with both planes selected uses twice the bytes: N bytes from I for plane 1, then the next N bytes for plane 2; VF is set if a pixel of either plane turns off. Pixel colour: background (neither plane), fill colour 1 (plane 1), fill colour 2 (plane 2), blend colour (both).
- **Memory:** 64 KB; the program counter and I are 16 bits wide and must not be limited to 12 bits. The call stack holds 16 levels; a call past 16 or a return with an empty stack stops the program with an error message, never a panic.
- **Sound:** the pattern buffer is 16 bytes = 128 1-bit samples, played while the sound timer is above zero, looping; playback rate = `4000 * 2^((pitch-64)/48)` Hz, pitch starts at 64 (4000 Hz). The playback position resets only when the sound timer reaches 0 or is set to 0. Octo starts the buffer as zeroes (silence). Example from the spec: pitch 247 = 56200.06 Hz; the pattern `00 00 FF FF` x4 has a period of 32 samples, so 1756.25 Hz.
- **XO-CHIP behaviour** (what 5-quirks.8o expects when `3` is picked; it follows Octo): `8XY1`/`8XY2`/`8XY3` leave VF alone; `FX55`/`FX65` end with I at I+X+1; sprites do not wait for the frame; sprites at the edge wrap around (not clipped), in lores and hires; `8XY6`/`8XYE` shift VY into VX; `BNNN` jumps to NNN + V0. Hires is 128x64 as in SUPER-CHIP.
- **Games carry their own settings** in chip8Archive's `programs.json` (`options`), which the shipped ROMs must use, read the same way as for the SUPER-CHIP games (`shiftQuirks`, `loadStoreQuirks`, `clipQuirks`, `jumpQuirks`, `vBlankQuirks`, `logicQuirks`: false/0 = the XO-CHIP behaviour above, true/1 = the other one), plus `tickrate` (instructions per frame) and the colours `backgroundColor`, `fillColor`, `fillColor2`, `blendColor`.
- **Chicken Scratch** (John Earnest, Octojam 7, XO-CHIP): howto "Key 6 starts it. Keys 5 7 8 9 move the chicken around the maze" = E starts, W A S D move; in play E pecks and Q shows where the chicken is (chicken.8o: `OCTO_KEY_E`, `OCTO_KEY_Q`). Hires. 500 instructions per frame; every quirk 0; colours background `#D5A08C`, fill `#7C4300`, fill 2 `#FD8100`, blend `#FD8100`.
- **Skyward** (tann, Jackie Kircher, Octojam 3, XO-CHIP): howto "Key 1 starts it. Keys 5 7 8 9 move the climber" = 1 starts; its readme: A left, D right, W jumps (again in mid-air for a double jump), S throws a spear (up to 3 on screen). Hires. 1000 instructions per frame; `loadStoreQuirks: true` = for this game FX55/FX65 leave I unchanged; the other quirks false; colours background `#121212`, fill `#4B636F`, fill 2 `#AF2D3D`, blend `#AF2D3D`.
- **Unknown XO-CHIP ROMs** (by `--platform xochip`) use the XO-CHIP behaviour above, 1000 instructions per frame, and a grey palette (background black, plane 1 light grey, plane 2 dark grey, both white); the spec leaves the colours to the implementation.
- The keypad layout and the key-release convention stay as they are (GOAL.md of the SUPER-CHIP goal, in goals/).

## Conventions
- The CHIP-8 keypad layout everywhere: keyboard `1 2 3 4 / Q W E R / A S D F / Z X C V` = hex `1 2 3 C / 4 5 6 D / 7 8 9 E / A 0 B F`; Octo's `OCTO_KEY_x` constants name the keyboard key x under this layout.
- Colours are 24-bit (`ESC[38;2;r;g;bm`); a terminal without true colour still shows the picture, nearest colours are fine.
- No audio is played over SSH: the status line marks sound, `--wav` records it.

## Done means
- CI on push and pull request (build, tests, clippy, fmt), as today, plus the XO-CHIP outcomes headless.
- A release: pushing a `v*` tag builds the linux x86_64 binary and publishes a GitHub Release with the CHANGELOG section as notes; the tag matches the Cargo.toml version, which moves to the next minor version.
- README: XO-CHIP section (the platform, colours, the two games and their keys, `--wav`).

## Non-goals
Playing audio through the speakers, a GUI window, more than two planes, Octo's assembler or source files (`.8o`), legacy (HP48) behaviour, a debugger.

## Constraints
- Rust, the existing cargo workspace: `chip8-core` (no I/O) + `chip8-cli`. No unsafe. No emulation or audio crates; the WAV writer is a few lines of std.
- ROMs: only freely licensed ones in `roms/`, with provenance in roms/LICENSES.md. The two new games are downloaded from their REFERENCES.md URLs into `roms/` as `chickenScratch.ch8` and `skyward.ch8` and listed in roms/LICENSES.md (chip8Archive, CC0), the same way as the earlier games.
- Never commit build output or binaries other than the ROMs.
