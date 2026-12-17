# Goal
`gb-cli`, a Game Boy (DMG, the original grey model) emulator written from scratch, that a person plays in their terminal over SSH: they point it at a `.gb` ROM and play it with the keyboard, in four shades of grey.

## How a person uses it
- `gb-cli ~/roms/libbet.gb` (any file name, any folder) starts the game. The 160×144 screen is drawn with half-block characters (two Game Boy rows per terminal row), so it needs a terminal of at least 160 columns by 73 rows; a smaller terminal gives a one-line message naming the size it needs, not a broken picture. A status line under the screen shows the cartridge title and the keys.
- Keys: arrow keys = Control Pad, `X` = A, `Z` = B, `Enter` = Start, `Backspace` = Select. Buttons pressed together (A + a direction) work as on the real console.
- The game runs at the Game Boy's own speed (about 59.7 frames a second).
- `Esc` or `q` quits and leaves the terminal as it was.
- `gb-cli --info ROM` prints the cartridge header and exits 0: title, cartridge type (by name, e.g. `MBC1`), ROM and RAM size, and whether the header checksum is valid.
- A missing file, a file too small to be a cartridge, or a cartridge type `gb-cli` does not support gives a one-line error and exit code 1, never a panic.
- Headless, for checks: `gb-cli --headless --frames N --screenshot out.png ROM` runs N frames without a terminal and saves the screen; `--serial` prints every byte the game sends to the serial port (link cable) to stdout; `--log FILE` writes one Gameboy Doctor line per executed instruction (format below).

## Success looks like
1. **CPU**: `gb-cli --headless --serial` on Blargg's `cpu_instrs.gb` prints each test's number and `ok` and ends by reporting that all tests passed (its exact last line: look it up by running it); each of the 11 individual ROMs prints `Passed` (Gameboy Doctor's README). With `--log`, the log of every individual ROM matches Gameboy Doctor's (`gameboy-doctor LOG cpu_instrs N` reports no difference).
2. **Timing**: Blargg's `instr_timing.gb` reports that it passed, over serial (exact text: look it up by running it).
3. **Graphics**: `gb-cli --headless --frames N --screenshot acid.png dmg-acid2.gb`, once the test has drawn its final picture, gives a picture identical, pixel for pixel, to dmg-acid2's `reference-dmg.png` (shades `#000000`/`#555555`/`#AAAAAA`/`#FFFFFF`, as the test says), and the same picture shows in the terminal.
4. **A real game**: *Libbet and the Magic Floor* starts, its screens look like the picture in REFERENCES.md, and a person can play a floor with the keyboard: roll with the arrows, jump with `X` + an arrow.
5. `gb-cli --info` on the three ROMs above prints `DMG-ACID2` / `ROM ONLY`, `CPU_INSTRS` / `MBC1`, `LIBBET` / `ROM ONLY`, all with valid checksums.

## Facts about the target
- **Hardware** (Pan Docs, "Specifications"): CPU clock 4.194304 MHz; screen 160×144; 59.73 frames a second; cycles per frame and per line: look up in Pan Docs, "Rendering".
- **No boot ROM**: the console's boot ROM is Nintendo's and is not used. Emulation starts at the state the boot ROM leaves (Pan Docs, "Power Up Sequence", DMG): A=$01, F=$B0, B=$00, C=$13, D=$00, E=$D8, H=$01, L=$4D, SP=$FFFE, PC=$0100; hardware registers as listed there for DMG (for example LCDC=$91, STAT=$85, BGP=$FC, DIV=$AB, IF=$E1, IE=$00).
- **Buttons** (Pan Docs, "Joypad Input"): 8 buttons, Start, Select, B, A and Down, Up, Left, Right, read through register $FF00; a pressed button reads as bit 0.
- **Cartridges** (Pan Docs, "The Cartridge Header"): title at $0134–$0143 in upper-case ASCII padded with $00 (newer cartridges use $0143 as the colour flag, so the title is then $0134–$0142); cartridge type at $0147: $00 ROM ONLY, $01–$03 MBC1 (with RAM / battery), $0F, $11, $13 MBC3 (timer / RAM / battery variants), $19–$1B MBC5 (full list: look up in the header page); header checksum at $014D over $0134–$014C (`x = x - byte - 1` per byte). Supported here: ROM ONLY and MBC1; MBC3 and MBC5 if time allows. The colour flag ($80 on libbet.gb and cpu_instrs.gb) means "colour-enhanced, also runs on the DMG": run it as a DMG.
- **Blargg's tests** (gb-test-roms readmes): results go to the screen and to the serial port too: each character is written to SB ($FF01) and then $81 to SC ($FF02). `cpu_instrs.gb` (MBC1) runs all 11 tests; the individual ones are in `cpu_instrs/individual/`. `instr_timing` needs the timer (TIMA, TMA, TAC).
- **Gameboy Doctor** (its README, MIT): one line per executed instruction, before it runs: `A:00 F:11 B:22 C:33 D:44 E:55 H:66 L:77 SP:8888 PC:9999 PCMEM:AA,BB,CC,DD` (PCMEM = the 4 bytes at PC). Its logs assume LY ($FF44) always reads $90: in `--log` mode only, LY reads $90. Supports the individual `cpu_instrs` ROMs only. Run: `gameboy-doctor LOGFILE cpu_instrs 3`.
- **dmg-acid2** (its README, MIT): a line-based renderer is enough. It uses the LY=LYC STAT interrupt; LCDC bits 0–6 (background, objects, 8×16 objects, both tile maps, $8000/$8800 tile addressing with signed indexes, window); the window's own line counter; at most 10 objects per line; between objects, the one with the lower X wins, on equal X the earlier one in OAM; OAM bit 7 = behind background, bits 5/6 = flips; in 8×16 mode bit 0 of the tile index is ignored.
- **Libbet and the Magic Floor** (Damian Yerrick, v0.08, zlib; its README): "Control Pad: Roll", "A + Control Pad: Jump". The floor tiles have four shades; leave 90 percent of the possible tracks and roll to the exit to win. A+B+Select+Start during play resets (v0.04 release notes). How it starts (title, instructions, the tutorial floor "Closet"): look it up by playing it and in its release notes.

## Conventions
- Keyboard layout (chosen for this project): arrows = Control Pad, `X` = A, `Z` = B, `Enter` = Start, `Backspace` = Select.
- Grey shades `#FFFFFF`, `#AAAAAA`, `#555555`, `#000000` for colours 0–3 (lightest to darkest), as dmg-acid2 uses.
- Addresses and bytes in hex as `$FF44` / `$90` (Pan Docs style).

## Done means
- CI on push and pull request: build, tests, clippy, fmt, plus outcomes 1–3 and 5 headless (test ROMs downloaded in CI from their REFERENCES.md URLs).
- A release: pushing a `v*` tag builds the linux x86_64 binary and publishes a GitHub Release with the CHANGELOG section as notes; the tag matches the Cargo.toml version.
- README: install, how to play (the keys), `--info`, the headless options, and which cartridge types work.

## Non-goals
Sound (a later goal), Game Boy Color and Super Game Boy features, the boot ROM, save files for battery RAM, the link cable beyond printing serial output, a debugger, a desktop window.

## Constraints
- Rust, a cargo workspace: `gb-core` (no I/O) + `gb-cli`. No unsafe. No emulation crates; a PNG crate is fine for screenshots.
- Written from scratch for this repo.
- ROMs: only freely licensed ones in `roms/`, with provenance in `roms/LICENSES.md`: `dmg-acid2.gb` (MIT) and `libbet.gb` (zlib), downloaded from their REFERENCES.md URLs. Blargg's test ROMs state no licence: download them at test time into a git-ignored folder, never commit them.
- Never commit build output or binaries other than those ROMs.
