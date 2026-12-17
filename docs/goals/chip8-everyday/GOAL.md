# Goal
The `chip8-cli` CHIP-8 / SUPER-CHIP / XO-CHIP emulator in this repo, played in a person's terminal over SSH, recognises any ROM a person brings by looking it up in the CHIP-8 database, and plays it with the platform, speed, settings, colours and keys it was written for, with no flags; and it gains a debugger in the terminal that pauses a game, steps it one instruction at a time, and shows its registers, stack and code. Every game and test ROM that plays today keeps playing exactly as it does.

## How a person uses it
- `chip8-cli ~/Downloads/outlaw.ch8` (any file name, any folder): a ROM the database knows starts with its own settings; the status line shows the game's title and its keys as keyboard keys (`W A S D move  E fire`). A ROM the database does not know runs as today (CHIP-8, 15 instructions per frame).
- `chip8-cli ~/roms/` opens the ROM list for that folder: every `.ch8`, `.c8`, `.sc8` and `.xo8` file in it, recognised ones with title, platform, year, authors and the first line of their description, others with their file name and `unknown`. Arrow keys + Enter start one, as in today's list. `chip8-cli` with no argument opens the list of `roms/` as today.
- `chip8-cli --info ROM` prints what was recognised and exits 0: title, authors, release, the platform it will run as, instructions per frame, each setting as the behaviour it gives (for example `FX55/FX65 leave I unchanged`), colours and keys; or `not in the CHIP-8 database (sha1 <hash>)`.
- `--platform chip8|schip|xochip`, given by the person, wins over the database.
- A ROM the database lists only for a platform chip8-cli does not run (MEGA-CHIP, CHIP-8X, two-page CHIP-8, hybrid VIP) gives one line naming that platform and exit code 1; with `--platform` it runs anyway.
- The debugger, with Octo's debugger keys: `i` in any game pauses it and opens the debugger pane (`i` again continues), `o` steps one instruction, `u` steps out (runs until the current subroutine returns), `l` steps over (a call runs until it returns). `b` sets or clears a breakpoint at an address typed in hex; `--break ADDR` (repeatable) sets one from the command line; `--debug` starts the game paused at its first instruction. A breakpoint pauses the game and the status line says `breakpoint 0x2A4`.
- The pane shows PC, I, V0–VF, the delay and sound timers, the call stack, the 8 bytes at I, and about 10 instructions around PC: address, opcode bytes and the instruction in Octo's syntax, the current one and breakpoints marked. Esc still goes back to the list and `q` quits, with the terminal as it was.
- A missing or invalid file gives a one-line error and exit code 1, never a panic.

## Success looks like
1. Nothing breaks: every shipped game plays as today, with the settings and colours it has today, and every test ROM still shows its pass screen on every platform; every existing check keeps passing.
2. Three games no code in this repo was written for play right, from the database alone, also under another file name (`cp roms/snake.ch8 /tmp/x.bin && chip8-cli /tmp/x.bin`):
   - **Snake**: SUPER-CHIP, 15 instructions per frame, background `#30283e`, snake `#84a174`, W A S D steer; matches `snake.gif`.
   - **Outlaw**: CHIP-8, 15 instructions per frame, background `#664400`, pixels `#aa4400`; W A S D move, E fires; matches `outlaw.gif`.
   - **Super NeatBoy**: XO-CHIP, 1000 instructions per frame, sprites clipped at the screen edges (not wrapped), colours `#100010` / `#e6e6fa` / `#ff1493` / `#ff1493`; A and D move, E jumps; matches `superneatboy.gif`.
3. `chip8-cli --info` on each of the three prints the values above; on a file of random bytes it prints the `not in the CHIP-8 database` line.
4. `chip8-cli roms/` lists every ROM there with its database title (test ROMs the database does not know by name keep today's titles).
5. Debugging works on the IBM logo (its first instructions: 0x200 `00E0` `clear`, 0x202 `A22A` `i := 0x22A`, 0x204 `600C` `v0 := 0x0C`, 0x206 `6108` `v1 := 0x08`, 0x208 `D01F` `sprite v0 v1 15`, 0x20A `7009` `v0 += 0x09`, 0x20C `A239` `i := 0x239`): `chip8-cli --debug roms/2-ibm-logo.ch8` shows `clear` at 0x200; `o` six times leaves PC at 0x20C with v0 = 0x15, v1 = 0x08, I = 0x22A and the first letter drawn; `--break 0x20C` pauses at the same place; in a game that calls subroutines, `u` inside one stops right after its `return` and `l` on a call stops at the instruction after it.
6. Headless for checks: `chip8-cli --headless --frames N --trace trace.txt ROM` writes one line per executed instruction (address, opcode bytes, Octo syntax, then V0–VF, I and the stack depth after it), and `--headless --break ADDR ROM` stops at the breakpoint, prints the debugger pane's contents as text and exits 0, so every debugger outcome has a command that proves it without a terminal.

## Facts about the target
- **The CHIP-8 database** (chip-8/chip-8-database, commit `6952c3f7441c8dbbdb3cd6e2383a1f4a85cd57cc`, REFERENCES.md): four JSON files. Lookup, from its README: SHA-1 of the ROM's bytes → `sha1-hashes.json` gives an index → that entry of `programs.json` (title, description, authors, release) → its `roms[<sha1>]` object (file, platforms, tickrate, colors, keys, quirkyPlatforms, …) → `platforms.json` and `quirks.json` give the platform's settings. 521 programs, 585 hashes at that commit.
- **Which platform:** `platforms` lists platforms from most to least desired; the first one chip8-cli runs is used. If `quirkyPlatforms` names a platform chip8-cli runs, that one is preferred: the platform's settings with the listed ones overridden (Super NeatBoy: `xochip` with `wrap: false`; Skyward: `xochip` with `memoryLeaveIUnchanged: true`).
- **Platforms chip8-cli runs** and their settings, from `platforms.json` (each is a set of the settings below plus the screen sizes chip8-cli has today): `originalChip8` (15 per frame), `modernChip8` (12), `chip48` and `superchip1` (30), `superchip` (30), `xochip` (100). Not run: `hybridVIP`, `twoPageChip8`, `chip8x`, `megachip8`.
- **Settings**, from `quirks.json`, each as the behaviour it gives when true / false:
  - `shift`: 8XY6/8XYE shift VX in place / shift VY into VX.
  - `memoryIncrementByX`: FX55/FX65 add X to I (new: chip48 and superchip1 use it).
  - `memoryLeaveIUnchanged`: FX55/FX65 leave I unchanged. With neither of these two, I ends at I+X+1.
  - `wrap`: sprites at the screen edge wrap to the other side / are clipped.
  - `jump`: BXNN jumps to XNN + VX / BNNN jumps to NNN + V0.
  - `vblank`: DXYN waits for the next frame / does not wait.
  - `logic`: 8XY1/8XY2/8XY3 set VF to 0 / leave VF alone.
- **Speed:** the ROM's `tickrate` (instructions per frame, 60 frames a second); without one, the platform's `defaultTickrate`.
- **Colours:** `colors.pixels`, ordered by pixel value: for one plane background then foreground; for two planes background (00), plane 1 (01), plane 2 (10), both (11). Without colours, today's palettes.
- **Keys:** `keys` maps `up down left right a b` to keypad values (16 added = a second keypad, which chip8-cli does not have). The status line names them as keyboard keys under the layout below: keypad 5 7 8 9 = W A S D, 6 = E, 4 = Q.
- **The shipped ROMs:** their settings today follow chip8Archive's `programs.json` and were checked by playing them. Where the database disagrees (it lists Danm8ku as `modernChip8` and The Binding of COSMAC as `superchip`), today's settings win for those exact ROMs. Of the test suite ROMs in `roms/` only `7-beep.ch8` is in the database; all of them stay as today.
- **The three new games** (chip8Archive, CC0, REFERENCES.md):
  - **Snake**, Timo Triisa, Octojam 1: database `superchip`, tickrate 15, colours `#30283e` / `#84a174`, keys up 5 left 7 down 8 right 9 (W A S D). How it starts: look it up in `snake.8o`.
  - **Outlaw**, John Earnest: database `modernChip8`, tickrate 15, colours `#664400` / `#aa4400`; its source header says "Move with ASWD and fire with E. Holding a direction while firing will fire an angled shot, which ricochets."
  - **Super NeatBoy**, John Earnest, Octojam 7: database `xochip` with `wrap: false`, tickrate 1000, colours `#100010` / `#e6e6fa` / `#ff1493` / `#ff1493`; its source header says move with A/D, jump with E (the arrows and space it also names are Octo's own keys, not CHIP-8 keys).
- **Octo's debugger keys** (Octo manual, "Debugging"): `i` interrupts and continues, `o` single-steps, `u` steps out, `l` steps over. None of them is a CHIP-8 key.
- **Octo's syntax for the disassembly** (Octo manual, "Statements", "Assignments", "Control Flow", "SuperChip", "XO-Chip"): for example 00E0 `clear`, 00EE `return`, 1NNN `jump 0xNNN`, 2NNN `:call 0xNNN`, BNNN `jump0 0xNNN`, 6XNN `vX := 0xNN`, 8XY4 `vX += vY`, 8XY6 `vX >>= vY`, ANNN `i := 0xNNN`, DXYN `sprite vX vY N`, FX29 `i := hex vX`, FX55 `save vX`, F000 NNNN `i := long 0xNNNN`, 5XY2 `save vX - vY`. A skip opcode reads as the `if … then` that compiles to it: 3XNN `if vX != 0xNN then`, 4XNN `if vX == 0xNN then`, 5XY0 `if vX != vY then`, 9XY0 `if vX == vY then`, EX9E `if vX -key then`, EXA1 `if vX key then`. Bytes that are no instruction show as `0xAB 0xCD`.

## Conventions
- The CHIP-8 keypad layout everywhere: keyboard `1 2 3 4 / Q W E R / A S D F / Z X C V` = keypad `1 2 3 C / 4 5 6 D / 7 8 9 E / A 0 B F`.
- Addresses and opcodes in hex as `0x2A4` and `6A02`; registers as Octo writes them (`v0`–`vF`, `i`).

## Done means
- CI on push and pull request (build, tests, clippy, fmt), as today, plus the outcomes above headless.
- A release: pushing a `v*` tag builds the linux x86_64 binary and publishes a GitHub Release with the CHANGELOG section as notes; the tag matches the Cargo.toml version, which moves to the next minor version.
- README: "Your own ROMs" (the database, `--info`, a folder list, `--platform`) and "Debugger" (the keys, `--debug`, `--break`, `--trace`).

## Non-goals
Looking anything up over the network, the platforms listed as not run, a second keypad, editing registers or memory from the debugger, Octo source files (`.8o`) and labels in the debugger, a profiler.

## Constraints
- Rust, the existing cargo workspace: `chip8-core` (no I/O) + `chip8-cli`. No unsafe. No emulation crates; a JSON crate (`serde_json`) is fine for reading the database.
- The database's four JSON files are copied into the repo at the commit above with its LICENSE (MIT) and built into the binary; provenance in the README or a LICENSES file.
- ROMs: only freely licensed ones in `roms/`, with provenance in roms/LICENSES.md. Snake, Outlaw and Super NeatBoy are downloaded from their REFERENCES.md URLs into `roms/` as `snake.ch8`, `outlaw.ch8` and `superneatboy.ch8` and listed in roms/LICENSES.md (chip8Archive, CC0); no per-ROM settings for them in code: theirs come from the database.
- Never commit build output or binaries other than the ROMs.
