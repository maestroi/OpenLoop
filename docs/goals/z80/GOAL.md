# Goal
The `i8080` emulator in this repo (CPU test runner, assembler, terminal game, CP/M 2.2 machine) gains a Zilog Z80 CPU, chosen with `--cpu z80`, that passes the standard Z80 instruction exercisers ZEXDOC and ZEXALL, both in the quick runner and from the `A>` prompt of the booted CP/M machine, in a person's terminal over SSH. The 8080 stays the default and keeps working exactly as today.

## How a person uses it
- `--cpu z80` picks the Z80 for every command that runs code: `i8080 cpm --cpu z80 ZEXDOC.COM` (the quick runner, no disk) and `i8080 boot --cpu z80 cpm.img`. Without the flag everything runs on the 8080, as today. `i8080 --help` names the flag and its two values, `8080` and `z80`.
- The person puts Z80 programs on a disk with `i8080 disk put cpm.img ZEXDOC.COM ZEXALL.COM`, boots with `--cpu z80`, and types `ZEXDOC` at `A>`. CP/M itself (8080 code) runs unchanged on the Z80.
- An unknown `--cpu` value gives a one-line error naming the two values and exit code 1.

## Success looks like
Each outcome is something a person sees on the terminal; that screen is the evidence.
1. Nothing that works today breaks. Under the default 8080, TST8080 still prints `CPU IS OPERATIONAL` and 8080EXM passes every group, both under `i8080 cpm` and from `A>`; the assembler, the game and every existing check still pass.
2. `i8080 cpm --cpu z80 ZEXDOC.COM` prints the banner `Z80 instruction exerciser`, then all 67 test lines ending `OK`, then `Tests complete`. No line shows `ERROR **** crc expected:`.
3. `i8080 cpm --cpu z80 ZEXALL.COM` gives the same screen: all 67 lines `OK`, then `Tests complete`.
4. From the real prompt: after `i8080 disk put cpm.img ZEXDOC.COM ZEXALL.COM`, `i8080 boot --cpu z80 cpm.img`, then `ZEXDOC` and `ZEXALL` at `A>` show the same screens as outcomes 2 and 3 and return to `A>`.
5. The 8080 still behaves like an 8080: `i8080 cpm ZEXDOC.COM` without `--cpu z80` does not end with all 67 lines `OK` and `Tests complete`.
6. Headless runs for checks: `i8080 boot --cpu z80 --headless --keys keys.txt cpm.img` (the key-file format of the CP/M goal) proves outcome 4 without a terminal and prints the console output.

## Facts about the target
- **The Z80 instruction set** is in Zilog's Z80 CPU User Manual (UM0080, REFERENCES.md): the 8080's instructions plus the CB, DD, ED and FD prefixed groups, IX and IY with displacements, the alternate register set (`EX AF,AF'`, `EXX`), relative jumps (`JR`, `DJNZ`), block moves and searches (`LDIR`, `CPIR`, ...), `IM 0/1/2`, and the I and R registers. The core also accepts interrupts as UM0080 describes (a maskable interrupt in mode 0, 1 or 2 when enabled, and the non-maskable interrupt to 0066h), proven by unit tests: CP/M never raises one, but a later machine built on this core (a Sega Master System) needs mode 1 and NMI.
- **Where the Z80 differs from the 8080 on shared opcodes** (UM0080, and Sean Young's "The Undocumented Z80 Documented", REFERENCES.md): flag bit 2 is parity after logic operations but overflow (P/V) after arithmetic; flag bit 1 is N (set by subtraction), which `DAA` uses to correct after a subtraction as well as after an addition; flag bits 3 and 5 copy bits of the result (documented in Young's paper); on the 8080 flag bit 1 is always 1 and bits 3 and 5 always 0. Opcodes that are undocumented duplicates on the 8080 (08h, 10h, 18h, 20h, 28h, 30h, 38h, CBh, D9h, DDh, EDh, FDh) are Z80 instructions. In 8080 mode nothing changes.
- **ZEXDOC and ZEXALL** (Frank D. Cringle, 1994, GPL v2 or later; sources and .COM files in z80emu's testfiles, REFERENCES.md) are CP/M programs loaded at 0100h that print through BDOS function 9 (strings ending in `$`) and function 2. Output: `Z80 instruction exerciser`, then one line per test group, the group's name padded with dots, then `  OK` or `  ERROR **** crc expected:XXXXXXXX found:XXXXXXXX`; at the end `Tests complete`, then a jump to 0000h (warm boot). Lines end in LF then CR (`10,13`). There are 67 test groups. The two programs are the same except that ZEXDOC masks flag bits 3 and 5 out of every compare (mask C7h) and ZEXALL checks all eight flag bits (mask FFh). Each group runs tens of thousands of test cases, so the programs run long; they need only the speed of the host. When a group fails, its name says which instructions to look at in UM0080 and Young's paper.

## Conventions
- The 8080 is the default CPU everywhere; the Z80 is only ever chosen by `--cpu z80`.
- Keys and console behave as in the CP/M goal: Backspace sends Ctrl-H, Enter is CR, `Ctrl-]` quits.
- Programs run at host speed, never throttled.

## Done means
- CI on push and pull request: build, tests, clippy, fmt; it downloads ZEXDOC.COM and ZEXALL.COM from their source URLs and runs outcomes 1-5 headless.
- A release: pushing a `v*` tag builds the linux x86_64 binary and publishes a GitHub Release with the CHANGELOG section as notes; the tag matches the Cargo.toml version, which moves to the next minor version.
- README gains a Z80 section: `--cpu z80`, and running ZEXDOC/ZEXALL (where to download them, not the files).

## Non-goals
Hard disks, BBC BASIC, C compilers and other Z80 software (the next goal), interrupt sources or peripherals in the CP/M machine (it raises none), CP/M 3 or ZCPR, the game on the Z80, cycle-exact timing, Z80-only machines (ZX Spectrum, Master System), undocumented Z80 behaviour beyond what ZEXALL checks.

## Constraints
- The existing Rust workspace: `i8080-core` (CPU and machines, no I/O), `i8080-asm`, `i8080-cli`. No unsafe. No emulator or CPU crates. The Z80 shares the 8080's memory and I/O interface; the existing 8080 checks are the guard that the 8080 did not change.
- ZEXDOC/ZEXALL (GPL) are not committed: the loop fetches them as references and CI downloads them. Never commit build output, disk images made by a run, or binaries.
