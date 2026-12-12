# Goal
An Intel 8080 emulator in Rust that a person uses in their terminal, over SSH. It runs the classic CP/M CPU test programs and prints their verdicts. It assembles 8080 source with its own assembler. It plays a small arcade game, written for this project in 8080 assembly, on a Space Invaders-compatible machine.

## How a person uses it
- `i8080 cpm TST8080.COM` runs a CP/M test program and prints what it prints, then exits with code 0. A missing or invalid file gives a one-line error and exit code 1, never a panic.
- `i8080 asm game.asm -o game.bin` assembles 8080 source (Intel mnemonics) into a binary. An error names the file, the line and what is wrong, and exits with code 1.
- `i8080` with no arguments opens a full-screen terminal UI. It lists the game and every `.bin` in `games/`, with a title and one line on how to play. Arrow keys and Enter start one. `i8080 play games/<name>.bin` starts one directly.
- The game fills the terminal, centred, with nothing left of the shell's old text. The status line shows the keys: `C coin  1 start  ←/→ or A/D move  Space fire  P pause  Esc back/quit`.
- Esc returns to the list. Esc in the list (or `q`) quits and leaves the terminal exactly as it was: cursor visible, echo on, prompt on a clean line.

## Success looks like
1. TST8080.COM prints `CPU IS OPERATIONAL` after executing 651 instructions in exactly 4924 cycles.
2. 8080PRE.COM prints `8080 Preliminary tests complete` (1061 instructions, 7817 cycles).
3. CPUTEST.COM prints `CPU TESTS OK`. The `ABCDEF...` letters it prints before that are passed tests, not errors.
4. 8080EXM.COM prints `PASS! crc is:<hex>` on every line and ends with `Tests complete`. It runs about 2.9 billion instructions, so it must finish in minutes, not hours.
5. The assembler, given TST8080.ASM, outputs the same bytes as TST8080.COM. The program is 0100h–06C5h (1478 bytes). The .COM file is 1536 bytes because CP/M pads it with zeros to a whole 128-byte record, so the output matches once zero-padded the same way. TST8080.PRN shows the expected bytes for every source line.
6. The game plays in the terminal: C inserts a coin, 1 starts, the player moves left and right and fires, enemies move and can be hit, the score changes, and the game ends and returns to its start screen. It runs at the machine's real speed: not a slideshow, not a blur. One short tap of a move key moves a small step; holding it keeps moving.
7. Headless runs for checks: `i8080 play --headless --frames N --screenshot out.png [--keys keys.txt] games/<name>.bin`. keys.txt has one line per event: frame number, keyboard key, press or release. Every outcome above has a command that proves it without a terminal.

## Facts about the target
- **CPU:** the Intel 8080, as documented in Intel's 8080/8085 Assembly Language Programming Manual (REFERENCES.md): every instruction with its flags (S, Z, AC, P, CY) and its cycle count. The 8085-only instructions (RIM, SIM) are not part of it.
- **CP/M test environment:** a `.COM` program is loaded at address 0100h and started there. It calls the operating system with `CALL 0005h`, with the function number in register C:
  - function 2: print the character in register E;
  - function 9: print the string at DE, which ends with `$`;
  - function 0, or a jump to address 0000h: the program has finished.
  
  Source: the Seasip CP/M BDOS reference. Nothing else of CP/M is needed.
- **Test programs** (from the altairclone.com `cpu_tests` folder; see REFERENCES.md):
  - TST8080: the Microcosm Associates 8080/8085 CPU diagnostic;
  - 8080PRE: the preliminary test of the CPU exerciser;
  - CPUTEST: the SuperSoft Associates Diagnostics II CPU test;
  - 8080EXM: the CPU exerciser with the correct result checksums built in, so it prints PASS or ERROR per instruction group.
  
  The pass texts and cycle counts above come from the superzazu/8080 README.
- **The machine (Space Invaders-compatible), from the Computer Archeology Space Invaders hardware page:**
  - Memory: ROM 0000–1FFF, work RAM 2000–23FF, video RAM 2400–3FFF. The RAM is mirrored from 4000.
  - Video: 256x224 pixels at 1 bit per pixel, 60 frames per second. The monitor is rotated 90° counter-clockwise, so the picture a person sees is 224 wide and 256 tall. Video byte 2400 is the lower-left corner and 3FFF the upper-right. The bit order within a byte: look up the raster diagram in REFERENCES.md.
  - Interrupts: two per frame, instruction 0xCF (RST 1, to 0008h) near the middle of the screen (line 96) and 0xD7 (RST 2, to 0010h) at the end of the picture (line 224).
  - CPU clock: 1.9968 MHz (MAME: 19.968 MHz master clock / 10), so about 33,000 cycles per frame.
  - Inputs, active high:
    - port 1: bit 0 coin, bit 1 2P start, bit 2 1P start, bit 3 always 1, bit 4 fire, bit 5 left, bit 6 right;
    - port 2: bits 0–1 ships, bit 3 bonus life, bits 4–6 player 2 fire/left/right, bit 7 coin info.
  - Shift register:
    - writing port 4 shifts the 16-bit register right by 8 and puts the new byte in the high half;
    - writing port 2 sets an offset 0–7;
    - reading port 3 returns `(register >> (8 - offset)) & 0xFF`. Examples from the page: offset 0 gives the high byte, offset 7 gives 1 bit of the high byte and 7 of the low byte.
  - Port 3 and port 5 writes are sounds, port 6 is the watchdog: accepted and ignored.
- **Display in a terminal:** draw the 224x256 picture upright with braille characters (2x4 dots per character), so it takes 112 columns x 64 rows plus a status line. Every pixel is shown; none is dropped or merged.

## Conventions
- Keyboard:
  - C coin, 1 one-player start, 2 two-player start;
  - Left/Right arrows or A/D move;
  - Space fire;
  - P pause, Esc back/quit.
  
  Lower and upper case. Terminals that send no key-release events get a short automatic release: a tap is a small step, a hold keeps moving.
- Assembler syntax: Intel mnemonics as in TST8080.ASM (ORG, EQU, DB, DW, DS, labels with a colon, `;` comments, numbers like `0FFH`).
- The game source lives in `games/<name>.asm` and is built by the project's own assembler as part of the build. Its machine code is never committed.

## Done means
- CI on push and pull request: build, tests, clippy, fmt. CI downloads the four test programs from their source URL and runs them all.
- A release workflow: pushing a `v*` tag builds the linux x86_64 binary and publishes it as a GitHub Release, with the CHANGELOG section as notes. The tag matches the Cargo.toml version.
- README: install (Releases download or `cargo install --path i8080-cli`), how to run the CPU tests, how to assemble, how to play, the key map.

## Non-goals
Sound output, the real Space Invaders ROM (the machine follows its documented hardware, but no copyrighted ROM is used or needed), the 8085, a full CP/M (disks, a command prompt), a GUI window, a debugger.

## Constraints
- Rust, cargo workspace: `i8080-core` (CPU and machine, no I/O), `i8080-asm` (the assembler), `i8080-cli` (CP/M runner, TUI, headless). No unsafe. No emulator or assembler crates; terminal handling may use one small crate (e.g. crossterm) or std only.
- The test programs are 8080 machine code run inside the emulator, never on the host. They are not committed to the repo: the loop fetches them as references, and CI downloads them (see LICENSES.md).
- Never commit build output or binaries.
