# Goal
OpenGB (command `opengb`, called `gb-cli` in the last goal), the terminal Game Boy (DMG) emulator, now runs more real games: the MBC3 and MBC5 cartridge types, battery saves that survive quitting, and the CPU, timer and DMA timing that games rely on, played in the terminal over SSH as before.

## How a person uses it
- The command is now `opengb` (binary, README, release asset and `--info`/error messages); `gb-cli` is not kept as a second name. Everything else from the last goal still works the same: `opengb ROM` plays it in the terminal as the last goal left it (real pixels through the terminal's graphics support, kitty, iTerm or sixel, at a whole-number scale that fits the window; half-block characters only where the terminal supports none of them), arrows = Control Pad, `X` = A, `Z` = B, `Enter` = Start, `Backspace` = Select, `Esc` or `q` quits and leaves the terminal as it was; `--info`, `--headless --frames N --screenshot`, `--serial` and `--log` unchanged.
- `opengb ~/roms/tobu.gb` on a cartridge with a battery (type names ending in `+BATTERY`): the game's saved data (high scores, unlocked levels) is written to `tobu.sav` next to the ROM when the person quits, and loaded from it the next time they start that ROM. A missing `.sav` file means a fresh cartridge; a `.sav` of the wrong size gives a one-line warning and a fresh cartridge, never a panic. In `--headless` mode the `.sav` is written when the run ends too, so a check can play, quit and restart.
- `p` pauses and resumes the game; while paused the status line says `PAUSED` and the picture stays on screen. The status line under the screen lists every key (including `p`).
- The game runs at the Game Boy's own speed (about 59.7 frames a second) without drifting: one minute of play is one minute of game time, also when the terminal is slow to draw (drop drawn frames, never slow the game down).
- A cartridge type `opengb` still does not support gives the same one-line error and exit code 1 as before, naming the type.

## Success looks like
1. **Cartridges**: Mooneye's MBC1 tests (every ROM in `emulator-only/mbc1/` except `multicart_rom_8Mb`) and MBC5 tests (every ROM in `emulator-only/mbc5/`) pass, headless; `opengb --info` prints `MBC3`, `MBC5`, `MBC5+RAM+BATTERY` etc. by name for those types.
2. **Timing**: Blargg's `mem_timing.gb` reports that all its tests passed over serial (exact text: look it up by running it), and these Mooneye acceptance tests pass, headless: all of `acceptance/timer/`, `acceptance/oam_dma/basic`, `reg_read`, `sources-GS`, `acceptance/interrupts/ie_push`, and `acceptance/` `if_ie_registers`, `intr_timing`, `ei_sequence`, `ei_timing`, `di_timing-GS`, `halt_ime0_ei`, `halt_ime1_timing`, `rapid_di_ei`, `div_timing`, `boot_regs-dmgABC`. Everything the last goal passed (cpu_instrs, instr_timing, Gameboy Doctor, dmg-acid2) still passes.
3. **Tobu Tobu Girl** (MBC1+RAM+BATTERY): starts, its title and play screens look like its screenshot in REFERENCES.md, and a person can play a level with the keyboard; a high score set in one run is still shown after quitting and starting it again (the `.sav` file).
4. **Renegade Rush** (MBC5+RAM+BATTERY): starts, its title screen looks like `screenshots/title.png` in REFERENCES.md, and a person can start a game and play it with the keyboard; what it saves survives a restart the same way.
5. `p` pauses and resumes both games; the status line shows `PAUSED`.

## Facts about the target
- **MBC5** (Pan Docs, "MBC5"): up to 8 MB ROM in 16 KB banks, the 9-bit ROM bank number written in two parts ($2000–$2FFF low 8 bits, $3000–$3FFF bit 8); bank 0 *can* be mapped at $4000–$7FFF (unlike MBC1); RAM enable at $0000–$1FFF ($0A enables); RAM bank number at $4000–$5FFF ($00–$0F); RAM of 8, 32 or 128 KB at $A000–$BFFF; writing 0 to the ROM bank number really selects bank 0.
- **MBC3** (Pan Docs, "MBC3"): 7-bit ROM bank number at $2000–$3FFF (writing 0 selects 1); RAM enable at $0000–$1FFF; $4000–$5FFF selects RAM bank $00–$07, or $08–$0C to map a clock register at $A000–$BFFF; writing $00 then $01 to $6000–$7FFF latches the clock. The clock (RTC) itself is a non-goal: the clock registers hold what was written to them and never tick; ROM banks and battery RAM work.
- **Battery RAM**: the cartridge's RAM ($A000–$BFFF) is what the battery keeps; its size comes from header byte $0149 (Pan Docs, "The Cartridge Header": $02 = 8 KB, $03 = 32 KB (4 banks), $04 = 128 KB, $05 = 64 KB). Battery types: $03 MBC1+RAM+BATTERY, $0F/$10/$13 MBC3 with battery, $1B and $1E MBC5 with battery.
- **Blargg's `mem_timing`** (its readme): checks on which cycle of an instruction the memory read or write happens: "For instructions which either read or write, but not both, the CPU makes the access on the last cycle. For instructions which read, modify, then write back, the CPU reads on the next-to-last cycle, and writes on the last cycle." It needs correct instruction timing and the timer (TAC, TIMA, TMA). It reports over serial (SB/SC) like `cpu_instrs`, test by test then a summary; the three single tests are in `mem_timing/individual/`. Use `mem_timing/`, not `mem_timing-2/` (that one reports on screen and at $A000 only).
- **Mooneye test suite** (its README, MIT): a passing test writes the Fibonacci numbers 3/5/8/13/21/34 to registers B/C/D/E/H/L, executes `LD B, B` (opcode $40) and sends the same six bytes over the serial port; a failing test writes $42 to all six registers and sends $42 six times. So `--serial` on a passing test prints bytes 3, 5, 8, 13, 21, 34. Tests ending `-GS` or with `dmgABC` in the name are meant to pass on the DMG; the prebuilt ROMs come in one zip (REFERENCES.md).
- **OAM DMA** (Pan Docs, "OAM DMA Transfer"): writing $XX ($00–$DF) to $FF46 copies $XX00–$XX9F into OAM ($FE00–$FE9F); the copy takes 160 M-cycles; which memory the CPU can reach during the copy: look up in that page.
- **Timer** (Pan Docs, "Timer and Divider Registers" and "Timer Obscure Behaviour"): DIV, TIMA, TMA, TAC at $FF04–$FF07; the obscure behaviour (DIV writes, TAC changes, the TIMA reload delay) is what `acceptance/timer/` tests: look it up there.
- **Tobu Tobu Girl** (Tangram Games, 2017; code MIT, graphics, text and music CC BY 4.0; its README): "An arcade platformer for the Game Boy." Cartridge `TOBU`, MBC1+RAM+BATTERY, 256 KB ROM, runs on the DMG. In its source (`game.c`): Left/Right move, a dash button plus a direction dashes that way (8 directions). Which Game Boy button dashes and what the title menu offers: look it up by playing it and in `game.c` / its itch.io page.
- **Renegade Rush** (quinnp, 2021, gbcompo21 shortlist; code MIT, it credits third-party asset packs, see its README): cartridge `RENEGADERUSH`, MBC5+RAM+BATTERY, 64 KB ROM, DMG only. What it is and its controls: look them up by playing it and on its Homebrew Hub / itch.io pages.

## Conventions
- Save files: `<ROM name without extension>.sav` in the ROM's folder, the raw cartridge RAM, byte for byte (the same layout other emulators use, so a `.sav` can move between them).
- Keyboard layout unchanged from the last goal; `p` = pause.
- Addresses and bytes in hex as `$FF46` / `$0A` (Pan Docs style).

## Done means
- CI also runs outcomes 1 and 2 headless (Mooneye zip and Blargg ROMs downloaded in CI from their REFERENCES.md URLs).
- A new release (minor version bump) on a `v*` tag, CHANGELOG section listing MBC3/MBC5, battery saves, pause and the timing tests.
- README titled OpenGB, using `opengb` throughout: the supported cartridge types (and that the MBC3 clock is not emulated), where `.sav` files go, the pause key.

## Non-goals
Pixel-accurate drawing (a pixel FIFO, mid-scanline changes; `mealybug-tearoom`, Mooneye `acceptance/ppu/`), the MBC3 real-time clock, sound (a later goal), Game Boy Color and Super Game Boy features, the boot ROM, Mooneye tests not listed above, save states, the link cable beyond printing serial output, a debugger, a desktop window.

## Constraints
- Unchanged from the last goal: Rust workspace `gb-core` (no I/O) + the CLI crate (renamed to `opengb`), no unsafe, no emulation crates, written from scratch.
- ROMs: `tobu.gb` (MIT + CC BY 4.0, credit Tangram Games in `roms/LICENSES.md`) may be committed in `roms/`. Renegade Rush (third-party assets), the Mooneye zip and Blargg's ROMs are downloaded at test time into a git-ignored folder from their REFERENCES.md URLs, never committed.
- Never commit `.sav` files or build output.
