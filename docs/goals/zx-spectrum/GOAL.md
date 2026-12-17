# Goal
On the `i8080` emulator's Z80 core (the previous goals), a person at their terminal, locally or over SSH, uses a ZX Spectrum 48K: `i8080 spectrum` switches it on to the Sinclair BASIC copyright screen, they type and run BASIC programs, and they load and play Spectrum software from `.tap` tapes and `.z80`/`.sna` snapshots, with the same terminal front-ends `i8080 play` has today (text blocks by default, real pixels with `--graphics` on kitty or sixel terminals). Everything the product does today keeps working.

## How a person uses it
- `i8080 spectrum` switches on a 48K Spectrum: white screen, and at the bottom `© 1982 Sinclair Research Ltd`, exactly what the ROM prints, with no cursor yet: the ROM leaves that line up until the first key press, which clears it, and from then on the editor shows the flashing `K` cursor (source: the ROM disassembly, REFERENCES.md). The person types BASIC the way the real machine takes it: in K mode (the flashing `K` cursor) a letter key gives that key's keyword, so P gives `PRINT`, then the rest is typed normally. ENTER runs a line or stores a numbered one; `RUN`, `LIST` work as on the real machine.
- `i8080 spectrum game.tap` switches on and loads the tape at once, as if the person had typed `LOAD ""` and pressed play: the program's own loader runs, a loading screen (`SCREEN$`) appears if the tape has one, and the program starts. With a tape given, `LOAD ""` typed in BASIC reads its next block, instantly. A block whose checksum is wrong gives the ROM's own `R Tape loading error`.
- `i8080 spectrum game.z80` (or `.sna`) starts the saved program at once, where it was saved.
- `i8080 spectrum --graphics …` shows real pixels as `play --graphics` does (kitty's graphics protocol on kitty, sixel elsewhere), with the border, at the Spectrum's aspect, letterboxed to the terminal. Without it, the screen is drawn with text blocks in colour.
- F2 saves a `.z80` snapshot of the running machine next to the loaded file (or in the current directory) and shows its name on one line; loading that snapshot later continues from the same moment.
- `Ctrl-]` quits from anywhere and leaves the terminal as it was. A missing or invalid file gives a one-line error and exit code 1, never a panic.
- For tests and scripts, the same headless mode as `play`: `i8080 spectrum --headless --frames N --screenshot out.png [--keys keys.txt] [file]` runs N frames (50 a second of Spectrum time, as fast as the host can) and writes the 256×192 picture with its border.

## Success looks like
1. `i8080 spectrum` shows the copyright screen above; typing `10 PRINT "HELLO"` (P in K mode, then SYMBOL SHIFT+P for `"`), ENTER, `RUN` (R in K mode), ENTER prints `HELLO` and then the report `0 OK, 10:1`.
2. Patrik Rak's z80test (REFERENCES.md): `i8080 spectrum z80doc.tap` and `z80full.tap` each end with `Result: all tests passed.` on screen (headless, as fast as the host can, is fine for this).
3. Castaway (REFERENCES.md): `i8080 spectrum castawy.tap` shows its loading screen like `loading.png`, then the game; in play it looks like `screenshot.png`, and O/P move left/right, Q jumps, SPACE fires, H pauses, as its README says.
4. F2 during Castaway writes a `.z80`; `i8080 spectrum` on that file continues the game from that moment.
5. `--graphics` on kitty and on a sixel terminal shows the same picture as the headless screenshot.

## Facts about the target
- Machine (World of Spectrum 48K reference, REFERENCES.md): 16K ROM at the bottom of memory, 48K RAM above it (0x4000-0xFFFF). The ULA draws the screen from the lowest 6912 bytes of RAM. 3.5 MHz Z80; one frame is (64+192+56)×224 = 69888 T-states, so 50.08 frames a second, with one maskable interrupt per frame; the ROM selects interrupt mode 1 (`IM 1`, ED 56 at 0x122E in the ROM).
- Screen (Sinclair wiki, Spectrum video modes): 256×192 pixels, bitmap from 0x4000. A pixel row y (0-191) and byte column x (0-31) are at `0x4000 | (y & 0xC0) << 5 | (y & 0x07) << 8 | (y & 0x38) << 2 | x` (the screen is in three thirds of 64 rows, interleaved). Attributes: one byte per 8×8 cell at `0x5800 + 32 × (y / 8) + x`.
- Attribute byte (Sinclair BASIC manual, chapter 16, ATTR): 128 if the cell flashes, + 64 if bright, + 8 × paper colour, + ink colour. Colours 0-7: black, blue, red, magenta, green, cyan, yellow, white. Bright makes both colours brighter; bright black is still black. Flashing cells swap ink and paper every 16 frames. RGB values: look up in REFERENCES.md.
- Border: an OUT to port 0xFE sets the border colour from bits 0-2 (bit 3 MIC, bit 4 EAR/speaker; sound is not part of this goal).
- Keyboard (48K reference): IN from port 0xFE with one high address line low reads one half-row of five keys in bits 0-4, 0 meaning pressed: A8 SHIFT Z X C V; A9 A S D F G; A10 Q W E R T; A11 1 2 3 4 5; A12 0 9 8 7 6; A13 P O I U Y; A14 ENTER L K J H; A15 SPACE SYM-SHIFT M N B (bit 0 first). Bit 6 is the tape input; bits 5 and 7 read as 1.
- `.tap` (Sinclair wiki, TAP format): blocks of a 2-byte little-endian length, then the flag byte (0x00 header, 0xFF data), the data and a checksum, the XOR of all bytes including the flag. A header's 17 bytes: type (0 program, 1 number array, 2 character array, 3 code), a 10-character name padded with spaces, data length, parameter 1 (autostart line, ≥32768 for none; or a code block's start address), parameter 2.
- `.sna` 48K (World of Spectrum formats): a 27-byte header (I; HL', DE', BC', AF'; HL, DE, BC, IY, IX; interrupt byte, bit 2 = IFF2; R; AF, SP; interrupt mode; border colour) then 49152 bytes of RAM. PC is on the stack and is restarted with RETN.
- `.z80` (World of Spectrum Z80 format): version 1 has a 30-byte header with PC at bytes 6-7; PC = 0 means version 2 or 3, whose extra header length (23, or 54/55) follows at byte 30, then memory blocks (2-byte length, 0xFFFF = 16384 bytes uncompressed; page number; data); for a 48K machine pages 8, 4, 5 are 0x4000, 0x8000, 0xC000. Compression: `ED ED xx yy` is yy repeated xx times; version 1 data ends with `00 ED ED 00`.
- The 48K ROM (Fuse emulator's `roms/48.rom`, REFERENCES.md): 16384 bytes, SHA-256 `d55daa439b673b0e3f5897f99ac37ecb45f974d1862b4dadb85dec34af99cb42`.

## Conventions
- Keyboard: letters, digits, SPACE and ENTER are the Spectrum keys of the same name. Shift is CAPS SHIFT. A typed symbol is sent as the Spectrum key combination that prints it (for `"`: SYMBOL SHIFT+P), as Spectrum emulators do; the symbol on each key is in the BASIC manual's keyboard (REFERENCES.md). Backspace is DELETE (CAPS SHIFT+0); the arrow keys are CAPS SHIFT+5/6/7/8.
- A terminal sends no key-release: a typed key is held down on the Spectrum long enough for the ROM and games to see it once, and a held key (the terminal's auto-repeat) stays down, so typing at normal speed gives each character once and holding O keeps moving left.
- The same front-ends, picture fitting and `Ctrl-]` as `i8080 play`.

## Done means
CI green; README and TRY-IT cover the Spectrum; a `v*` tag builds the linux x86_64 binary and publishes the GitHub Release with the CHANGELOG section as notes, as today.

## Non-goals
Sound (beeper or AY); the 128K and later models; `.tzx` tapes; loading at real tape speed with border stripes; cycle-exact contended memory and border effects; joysticks (keys only).

## Constraints
Rust, in the existing workspace. The 48K ROM may be committed and embedded in the binary: Amstrad allows distributing the Spectrum ROMs but keeps the copyright, and they may not be sold (LICENSES.md; keep that text with the ROM). z80test and Castaway are test inputs, fetched from their URLs (REFERENCES.md), not committed. No build output, disk images or snapshots made by a run in git.
