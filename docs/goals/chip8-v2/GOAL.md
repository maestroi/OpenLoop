# Goal
A CHIP-8 emulator in Rust that a person plays in their terminal, over SSH: they run `chip8-cli`, pick a game from a list and play it with the keyboard.

## How a person uses it
- `chip8-cli` with no arguments opens a full-screen terminal UI listing the ROMs in `roms/` (title and one line on how to play); arrow keys + Enter start one. `chip8-cli roms/br8kout.ch8` starts a game directly.
- The game fills the terminal (64x32 pixels drawn with unicode half-blocks, so 64 columns x 16 rows plus a status line), centred, nothing left of the shell's old text. The status line shows the game's keys and `P pause  Esc back/quit`.
- Esc returns to the list; Esc in the list (or `q`) quits and leaves the terminal exactly as it was (cursor visible, echo on, prompt on a clean line).
- A missing or invalid file gives a one-line error and exit code 1, never a panic.

## Success looks like
1. Br8kout plays: the paddle slides with A and D, the ball bounces, bricks disappear when hit, the score changes; at the right speed (not a slideshow, not a blur).
2. Danm8ku plays: its title shows, a key starts it, the ship moves with W A S D and the bullet waves come; after a hit it waits for a key.
3. The test ROMs show their documented pass screens: 2-ibm-logo (the IBM logo), 3-corax+ (all checkmarks), 4-flags (all checkmarks), 6-keypad (each key lights when pressed, using the same keyboard layout).
4. Headless runs for checks: `chip8-cli --headless --frames N --screenshot out.ppm [--keys keys.txt] ROM` (keys.txt: frame number, keyboard key, press/release), so every outcome above also has a command that proves it without a terminal.

## Facts about the target
- Keypad layout (CHIP-8 convention, COSMAC VIP): keyboard `1 2 3 4 / Q W E R / A S D F / Z X C V` = hex `1 2 3 C / 4 5 6 D / 7 8 9 E / A 0 B F`, lower and upper case. Every ROM uses this one map; no per-game aliases, no digit-key mapping.
- Br8kout (SharpenedSpoon, chip8Archive): "Keys 7 and 9 slide the paddle" = keyboard A and D. Speed: 7 instructions per frame. Quirks: Octo defaults (shift, load/store and vF-order quirks off).
- Danm8ku (buffi, chip8Archive): "Survive 8 waves of exciting bullet patterns". No shooting. Keys hex 5 7 8 9 = W A S D (source: `posttitle` and the movement checks in danm8ku.8o). Waits for a key on the title and after a hit. Speed: 1000 instructions per frame. Quirks: Octo defaults. Plain CHIP-8 (no XO-CHIP opcodes in the source).
- Timers (delay, sound) tick at 60 Hz; the screen is drawn once per 60 Hz frame. Speed is set per ROM: built-in defaults for the shipped games (above), 15 instructions per frame for others, `--speed N` overrides.
- Test ROM pass screens and what each checks: the Timendus chip8-test-suite README (see REFERENCES.md); compare with its pictures.

## Conventions
- The keypad layout above, everywhere: TUI, --keys files, --help, README.
- Sound: track the sound timer; show a beep marker in the status line (no audio output).

## Done means
- CI on push and pull request (build, tests, clippy, fmt).
- A release workflow: pushing a `v*` tag builds the linux x86_64 binary and publishes it as a GitHub Release with the CHANGELOG section as notes; the tag matches the Cargo.toml version.
- README: install (Releases download or `cargo install --path chip8-cli`), how to play, the key map.

## Non-goals
Cycle accuracy, passing 5-quirks.ch8 exactly, audio output, SUPER-CHIP/XO-CHIP, a GUI window, a debugger.

## Constraints
- Rust, cargo workspace: `chip8-core` (no I/O) + `chip8-cli`. No unsafe. No emulation crates; terminal handling may use one small crate (e.g. crossterm) or std only.
- ROMs: only the freely licensed ones in `roms/`; provenance in roms/LICENSES.md.
- Never commit build output or binaries.
