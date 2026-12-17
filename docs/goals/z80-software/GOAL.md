# Goal
On the `i8080` emulator's Z80 mode (the previous goal), a person at their terminal, over SSH, uses real Z80 software: `i8080 basic` switches straight into BBC BASIC the way the Z80 home computers of the early 1980s started in BASIC, and under CP/M on a 4 MB hard disk they write a C program and build and run it with the HI-TECH C compiler. Everything the product does today keeps working.

## How a person uses it
- `i8080 basic` starts BBC BASIC (Z80) at once, on the Z80, with no CP/M prompt first: the screen shows BBC BASIC's sign-on and its `>` prompt. The person types numbered lines, `RUN`s and `LIST`s them, and `BYE` leaves the emulator back at their shell with the terminal as it was (`Ctrl-]` also quits from anywhere). BBC BASIC ships inside the emulator, so nothing has to be downloaded first.
- `i8080 basic work.img` does the same with a disk: `SAVE "SQUARES"` writes the program to the image and `LOAD "SQUARES"` reads it back, also after the next start. Without an image, BASIC runs on a blank in-memory disk, and the one line shown before the sign-on says that saved programs are lost on exit.
- `i8080 mkdisk --hd work.img` writes a new 4 MB hard-disk image (the format below) holding the Digital Research tools as files, as `mkdisk` does for the 8" disk. `i8080 disk ls/put/get` work on both kinds of image; the kind is known from the file size, and an image of any other size gives a one-line error.
- `i8080 boot --cpu z80 work.img` with the hard disk as drive A: shows the same one-line sign-on and `A>` as the 8" boot. That disk has no system tracks, so the emulator loads CP/M itself on cold and warm boot. A second image, if given, is drive B: (either kind).
- HI-TECH C: the person puts the compiler files and `HELLO.C` on the hard disk with `i8080 disk put`, boots, and types `C HELLO.C` at `A>`; then `HELLO` runs the program it built.
- A missing or invalid file gives a one-line error and exit code 1, never a panic.

## Success looks like
Each outcome is something a person sees on the terminal; that screen is the evidence.
1. Nothing that works today breaks: the 8080 tests, ZEXDOC and ZEXALL under `--cpu z80`, the 8" CP/M disk, the assembler, the game and every existing check still pass.
2. `i8080 basic` shows `BBC BASIC (Z80) Version 5.00` and `(C) Copyright R.T.Russell 2025`, then `>`. Typing `10 FOR I=1 TO 3`, `20 PRINT I*I`, `30 NEXT`, `RUN` prints three lines ending in `1`, `4` and `9`; `LIST` shows the three lines; `BYE` returns to the shell prompt on a clean line.
3. A saved BASIC program survives: `i8080 basic work.img`, type the program, `SAVE "SQUARES"`, `BYE`; start `i8080 basic work.img` again, `LOAD "SQUARES"`, `RUN` prints the same three lines; `i8080 disk ls work.img` lists `SQUARES.BBC` (BBC BASIC adds `.BBC` when no extension is given, per its manual).
4. The hard disk works: `i8080 mkdisk --hd work.img`, `i8080 boot --cpu z80 work.img`, `DIR` at `A>` lists the Digital Research tools, and `STAT` reports about 4 MB of space. `cpmls -f z80pack-hd work.img` (cpmtools) lists the same files as `i8080 disk ls work.img`.
5. HI-TECH C builds and runs a program on the emulated machine: `HELLO.C` holding `main() { printf("hello, world\n"); }` is put on the hard disk with the compiler files; `C HELLO.C` at `A>` shows the compiler's sign-on (`Hi-Tech C Compiler (CP/M-80) V3.09-…`, `Copyright (C) 1984-87 HI-TECH SOFTWARE`) and returns to `A>`; `HELLO` prints `hello, world`. The same `HELLO.COM` run by the 8080 (`i8080 cpm HELLO.COM`) prints `This CP/M program requires a Z80 CPU.` instead.
6. Headless runs for checks: `i8080 basic --headless --keys keys.txt [work.img]` and `i8080 boot --cpu z80 --headless --keys keys.txt work.img` (the key-file format of the CP/M goal) prove outcomes 2-5 without a terminal and print the console output.

## Facts about the target
- **BBC BASIC (Z80)** by R.T. Russell (BBCZ80 repo, REFERENCES.md): zlib-style licence (`licence.txt`), which allows shipping the unmodified program with this one; the README adds that the name "BBC BASIC" is used by permission of the BBC and does not pass to a derived or forked work, so the emulator ships the original file, unchanged. The ready-built CP/M program is `bin/cpm/BBCBASIC.COM`. It needs a Z80 and CP/M 2.2 or later (`src/DIST.Z80`) and calls CP/M through BDOS at 0005h. Its sign-on is `BBC BASIC (Z80) Version 5.00` followed by `(C) Copyright R.T.Russell 2025`; the prompt is `>`; `BYE` returns to CP/M with a warm boot (`src/MAIN.Z80`, `src/DIST.Z80`). The generic CP/M build has no screen control: its clear-screen does nothing. `SAVE`/`LOAD` and the rest of the language are in the BBC BASIC (Z80) manual (REFERENCES.md).
- **HI-TECH C v3.09** for CP/M (REFERENCES.md: agn453/HI-TECH-Z80-C) is "provided free of charge for any use, private or commercial, strictly as-is", on condition that the copyright remains with HI-TECH Software. The files are in its `dist/` folder: the driver `C309-22.COM`, installed as `C.COM`; the passes `CPP.COM`, `P1.COM`, `CGEN.COM`, `OPTIM.COM`, `ZAS.COM`, `LINQ.COM`; the start-up module `CRTCPM.OBJ`, the library `LIBC.LIB` and the `*.H` headers. The driver runs its passes from drive A:, user 0 (its own session listings in the README show `0:A:CPP ...`, `0:A:LINQ ... 0:A:CRTCPM.OBJ ... 0:A:LIBC.LIB`), so the compiler lives on drive A:; the README's sessions also show a program named after its source file being run by that name (`c ... testovr.c`, then `testovr`). Together these files are about 300 KB, more than the 8" disk's 241 KB, which is why drive A: is the hard disk. Programs it builds check the CPU at start and print `This CP/M program requires a Z80 CPU.` on an 8080.
- **The 4 MB hard-disk format is z80pack's** (its CP/M 2.2 BIOS `cpmsim/srccpm2/bios.asm`, and the `z80pack-hd` entry in cpmtools' diskdefs, REFERENCES.md): 128-byte sectors, 128 sectors per track, 255 tracks (an image is 4,177,920 bytes), no system tracks (track offset 0), no skew; 2K blocks (block shift 4, mask 15, extent mask 0), disk size 2040 blocks (DSM 2039), 1024 directory entries (DRM 1023, alloc 0 and alloc 1 both FFh), check size 0. The 8" format stays exactly as in the CP/M goal.

## Conventions
- Disk images are plain files in their standard layouts, so standard tools read them: cpmtools (`cpmls -f z80pack-hd work.img`, `cpmls -f ibm-3740 cpm.img`) lists the same files as `i8080 disk ls`.
- Keys and console behave as in the CP/M goal: Backspace sends Ctrl-H, Enter is CR, `Ctrl-]` quits.
- Programs run at host speed, never throttled.

## Done means
- CI on push and pull request: build, tests, clippy, fmt; it installs cpmtools, downloads the HI-TECH C files from their source URL, and runs outcomes 1-5 headless.
- A release: pushing a `v*` tag builds the linux x86_64 binary and publishes a GitHub Release with the CHANGELOG section as notes; the tag matches the Cargo.toml version, which moves to the next minor version.
- README gains sections for `i8080 basic` (with BBC BASIC's licence and credit) and for the hard disk and HI-TECH C (where to download the compiler, not the files; a first program).

## Non-goals
Other BASICs or ROMs from real home computers, screen control or graphics in BBC BASIC (the generic CP/M build has none), interrupt sources or peripherals, CP/M 3 or ZCPR, the game on the Z80, hard-disk formats other than z80pack's 4 MB one, cycle-exact timing, Z80-only machines (ZX Spectrum, Master System).

## Constraints
- The existing Rust workspace: `i8080-core` (CPU and machines, no I/O), `i8080-asm`, `i8080-cli`. No unsafe. No emulator, assembler or CP/M crates.
- `BBCBASIC.COM` may be committed, unmodified, with its `licence.txt` in LICENSES.md, and built into the binary. The HI-TECH C files are not committed: the loop fetches them as references and CI downloads them. Never commit build output, disk images made by a run, or other binaries.
