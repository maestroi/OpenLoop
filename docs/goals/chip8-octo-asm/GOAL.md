# Goal
`chip8-cli asm` compiles Octo assembly language (`.8o` files) into CHIP-8, SUPER-CHIP and XO-CHIP ROMs byte for byte as Octo's reference compiler does, so a person writes their own game in a text editor over SSH, builds it with one command and plays and debugs it in the `chip8-cli` emulator in this repo. Everything the product does today keeps working.

## How a person uses it
- `chip8-cli asm game.8o game.ch8` writes the ROM; `chip8-cli asm game.8o` writes it to standard output; `-s syms.csv` also writes the program's symbols. The same arguments as Octo's `octo-cli <source> [<destination>] [-s <symfile>]`.
- A mistake in the source gives octo-cli's own message on standard error, `(line:column) message`, for example `(2:3) The name 'thing' has already been defined.`, exit code 1 and no ROM written.
- `chip8-cli game.8o` compiles and plays the source in one step, with the settings the CHIP-8 database gives the built ROM when it knows it (so `chicken.8o` plays as Chicken Scratch with its colours), otherwise as XO-CHIP, Octo's own platform; `--platform` wins over both. A compile error shows the same one-line message and plays nothing.
- With a `.8o`, the debugger (`i`, `o`, `u`, `l`, `--debug`, `--break`) shows the source's label names in its disassembly and at the current address, `--break` also takes a label name (`--break main`), and every `:breakpoint name` in the source pauses the game there with `breakpoint name` on the status line.

## Success looks like
1. Nothing breaks: every game and test ROM plays as today, the debugger and ROM recognition work as today, every existing check keeps passing.
2. Octo's own compiler tests pass (c-octo's `tests/` folder, REFERENCES.md): each of the 23 programs that has a `.ch8` compiles to exactly those bytes, and each of the 51 that has a `.err` writes exactly that text on standard error (as c-octo's `scripts/test_compiler.sh` compares them, trailing CR ignored), with exit code 1.
3. Real games build from source: c-octo's `tests/chickenscratch.8o` compiles to the same bytes as `roms/chickenScratch.ch8`, and `tests/superneatboy.8o` to the same bytes as `roms/superneatboy.ch8` (both checked: their SHA-1s match); `chip8-cli` on each `.8o` plays the game as its ROM does.
4. The symbol file matches octo-cli's: the README's `symdemo.8o` example gives exactly the CSV the README shows (`type,name,value`, then the breakpoint, constants including labels, aliases including `unpack-hi`/`unpack-lo`, and monitors).
5. A person's first program works: a few lines written from the Octo manual (a `: main` label, `v0 := 5`, `i := hex v0`, `sprite v1 v1 5`, `loop again`) build, run and show a 5 on the screen; a typo in it gives the `(line:column)` message.
6. Debugging the source: `chip8-cli --debug chicken.8o` shows label names at their addresses, and `--break main` and a `:breakpoint` added to the source both pause the game where they are.

## Facts about the target
- **The language** is Octo's manual (REFERENCES.md), all of it: labels and `main`, `:call`, `;`/`return`, comments, `0x`/`0b` numbers, `:const`, `:alias` (with `{ }` expressions), every statement, assignment and control structure (`if … then`, `if … begin … else … end`, `loop … again`, `while`, the `<`/`>`/`<=`/`>=` pseudo-ops), `:unpack` (also `long`), `:next`, `:org`, `:macro` with `CALLS`, `:calc` (its operators; strictly right-to-left evaluation unless parenthesised; bitwise operators on 32-bit signed integers, the rest floating point; `@`, `HERE`, `E`, `PI`, `strlen`), `:byte` (also `:byte { … }`), `:pointer`, string literals with the escapes `tnrv0\"`, `:stringmode` (`CHAR`, `INDEX`, `VALUE`), the SuperChip and XO-Chip statements, and the out-of-band `:breakpoint`, `:monitor` and `:assert`.
- **Instruction encodings** follow the opcodes chip8-cli already runs; the XO-CHIP ones are in Octo's XO-ChipSpecification.md (for example `i := long NNNN` is 4 bytes, `F000 NNNN`).
- **Anything the manual leaves open** (error wording, where a program starts, how a forward reference is patched, how `:calc` rounds) follows c-octo's compiler, `src/octo_compiler.h` at the pinned commit, which is MIT licensed; the 51 error tests show the exact wording for the errors they cover.
- **octo-cli** (c-octo README): `usage: ./octo-cli <source> [<destination>] [-s <symfile>]`; without a destination the ROM goes to standard output; the symbol file is a CSV of breakpoints, constants (labels included), aliases and monitors, as the README's `symdemo` example shows. Octocarts (`.gif`) are octo-cli's too, but not part of this goal.
- **Checking new programs against the reference:** octo-cli builds from the pinned c-octo commit with `make cli` and a C compiler alone (no SDL); a check may build it outside the repo and compare its output with `chip8-cli asm` on any program.
- **The test corpus** (c-octo `tests/` at the pinned commit): 74 `.8o` files, 23 with a reference `.ch8` and 51 with a reference `.err` (`empty.8o` among them), plus `maze.ch8` with no source (not a test). MIT licensed, like the rest of c-octo.

## Conventions
- The CHIP-8 keypad layout everywhere: keyboard `1 2 3 4 / Q W E R / A S D F / Z X C V` = keypad `1 2 3 C / 4 5 6 D / 7 8 9 E / A 0 B F`; Octo's `OCTO_KEY_x` constants are the keypad value of keyboard key x under this layout (`OCTO_KEY_W` = 5).
- Source files are UTF-8 text with `.8o` as their extension; a leading byte-order mark is ignored (chip8Archive's sources start with one).

## Done means
- CI on push and pull request (build, tests, clippy, fmt), as today, plus the c-octo compiler tests and the outcomes above.
- A release: pushing a `v*` tag builds the linux x86_64 binary and publishes a GitHub Release with the CHANGELOG section as notes; the tag matches the Cargo.toml version, which moves to the next minor version.
- README: "Write your own game" (`chip8-cli asm`, running a `.8o`, a first program, errors, the symbol file, debugging with labels and `:breakpoint`).

## Non-goals
Octocarts (`.gif` in or out), Octo's editor and sprite or audio tools, `:monitor` display in the debugger (it is parsed and written to the symbol file only), a disassembler that writes `.8o`, any assembly syntax other than Octo's.

## Constraints
- Rust, the existing cargo workspace: `chip8-core` (no I/O) + `chip8-cli`; the compiler may be its own crate in the workspace. No unsafe. No emulation or parser-generator crates.
- c-octo's test files are copied into the repo (for example `chip8-cli/tests/octo/`) at the pinned commit with c-octo's LICENSE.txt (MIT) and their provenance; a port of c-octo's compiler logic keeps that notice.
- Never commit build output, octo-cli binaries or binaries other than the ROMs and the copied reference `.ch8` files.
