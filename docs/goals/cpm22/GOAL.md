# Goal
The existing `i8080` emulator in this repo (CP/M test runner, assembler, terminal game) gains a second use: a person boots the real Digital Research CP/M 2.2 from a disk image in their terminal, over SSH, and works at its `A>` prompt: list files, run programs, edit and assemble with CP/M's own tools, and keep what they wrote on the disk. Everything the product does today keeps working.

## How a person uses it
- `i8080 mkdisk cpm.img` writes a new bootable 8" disk image: the CP/M system on its system tracks and the Digital Research tools (PIP, ED, ASM, LOAD, STAT, DDT, DUMP, SUBMIT, XSUB) as files. An existing file is never overwritten without `--force`.
- `i8080 boot cpm.img [b.img]` boots it. The screen shows a one-line sign-on (`64K CP/M 2.2` and the emulator's version), then `A>`. A second image, if given, is drive B:.
- At `A>` the person types CP/M commands exactly as on the real system: `DIR`, `TYPE DUMP.ASM`, `STAT`, `B:`, `ED HELLO.ASM`, `ASM HELLO`, `LOAD HELLO`, `HELLO`. Ctrl-C at the start of a line reloads CP/M (warm boot), as on the real system.
- Everything written to a disk (PIP, ED, SAVE, ASM output) is in the image file right after the program finishes, and is still there after the next `i8080 boot`.
- `Ctrl-]` quits the emulator from anywhere (CP/M itself uses every other control key) and leaves the terminal exactly as it was: cursor visible, echo on, prompt on a clean line.
- `i8080 disk ls cpm.img`, `i8080 disk put cpm.img FILE...` and `i8080 disk get cpm.img NAME [-o out]` move files between the host and an image without booting.
- `i8080 cpm FILE.COM`, `i8080 asm`, `i8080 play` and the bare `i8080` game list work exactly as they do today. The new commands follow the same rule: a missing or invalid file gives a one-line error and exit code 1, never a panic.

## Success looks like
1. Nothing that works today breaks: the four CPU test programs still pass under `i8080 cpm`, TST8080.ASM still assembles to TST8080.COM, the game still builds and plays. The repo's existing checks for these keep passing.
2. The project's assembler reads Digital Research source as written: `i8080 asm DUMP.ASM` (the original from cpm2-plm.zip) gives the same bytes as DUMP.COM over the length of its output; the output is within DUMP.COM's last 128-byte record, the rest is CP/M's record padding.
3. `i8080 boot cpm.img` reaches `A>`, and `DIR` lists the tools in CP/M's own format (`A: PIP      COM : ED       COM ...`). `TYPE` of a missing file prints `NO FILE`.
4. The test programs run from the real prompt: after `i8080 disk put cpm.img TST8080.COM 8080EXM.COM`, typing `TST8080` at `A>` prints `CPU IS OPERATIONAL` and returns to `A>`; `8080EXM` passes every group.
5. CP/M's own tools work on the emulated machine: `ASM DUMP` then `LOAD DUMP` at `A>` produce a DUMP.COM that matches the shipped DUMP.COM the same way as outcome 2, and `DUMP DUMP.COM` prints its hex.
6. A file written inside CP/M survives: `ED NOTE.TXT` (`I`, type a line, Ctrl-Z, then `E` to save; the ED commands are in the CP/M 2.2 User's Guide), quit with `Ctrl-]`, boot again, `TYPE NOTE.TXT` shows the line; `i8080 disk get` gives the same text on the host.
7. Headless runs for checks: `i8080 boot --headless --keys keys.txt --until 'A>' cpm.img` types the keys (one line per event: a delay in milliseconds and the text to type, `^C` for control keys) and prints the console output; every outcome above has a command that proves it without a terminal.

## Facts about the target
- **CPU:** the Intel 8080, as documented in Intel's 8080/8085 Assembly Language Programming Manual (REFERENCES.md): every instruction with its flags (S, Z, AC, P, CY) and its cycle count. The 8085-only instructions (RIM, SIM) are not part of it.
- **The quick runner `i8080 cpm`** stays as it is: a stand-in for the BDOS, no disk. The real BDOS replaces it only under `i8080 boot`.
- **CP/M 2.2 is Digital Research's own code, assembled by this project:** the CCP (command processor) from `OS2CCP.ASM` and the BDOS from `OS3BDOS.ASM`, both in cpm2-plm.zip ("CP/M 2.2 ORIGINAL SOURCE"). As shipped they are set for relocation (`org 000h` / `org 0800h` when `testing` is false); this project assembles them for a 64K system. The 64K addresses come from `CBIOS.ASM` in the same zip with `msize equ 64`: `bias = (msize-20)*1024`, CCP at `3400h+bias` = E400h, BDOS at `ccp+806h` (entry EC06h; the BDOS starts at EC00h), BIOS at `ccp+1600h` = FA00h.
- **Digital Research assembler syntax** used in those sources, all of which the project's assembler must read: `!` separates several statements on one line (`cpi 61h! rc`); `if`/`else`/`endif` with `true`/`false` equates; `not`, `and`, `or`, `shl`, `shr`, `mod` in expressions; `$` is the current address; `title '...'`; a label alone on a line followed only by a comment (`OPENOK:	;OPEN OPERATION OK...`); upper or lower case. CP/M text files end at the first Ctrl-Z (1Ah) and are padded to 128-byte records; everything from the first 1Ah on is not source.
- **The BIOS is written by this project in 8080 assembly** and built by its own assembler during the build. It follows `CBIOS.ASM` (Digital Research's skeletal BIOS) and the CP/M 2.2 Alteration Guide: 17 jump vectors at FA00h in this order: BOOT, WBOOT, CONST, CONIN, CONOUT, LIST, PUNCH, READER, HOME, SELDSK, SETTRK, SETSEC, SETDMA, READ, WRITE, LISTST, SECTRAN. Its console and disk calls talk to the emulator through I/O ports the project defines.
- **Disks: the standard IBM 3740 8" single-density format,** from `CBIOS.ASM`'s disk parameter block: 77 tracks, 26 sectors per track, 128 bytes per sector (an image is 256,256 bytes); 2 reserved system tracks; 1K blocks (block shift 3, mask 7), disk size 243 blocks, 64 directory entries (alloc 0 = 192), check size 16. Logical sectors map to physical ones through the skew table `1,7,13,19,25,5,11,17,23,3,9,15,21,2,8,14,20,26,6,12,18,24,4,10,16,22`. The two images in 22srcimg.zip are real disks in this format (directory at track 2), useful to test `disk ls`/`disk get` and as drive B:.
- **Booting:** page zero holds `JMP` to the BIOS warm start at 0000h, the IOBYTE at 0003h, the current disk at 0004h and `JMP` to the BDOS at 0005h. Cold boot sets these, prints the sign-on and enters the CCP with the current disk; warm boot (Ctrl-C, or a program jumping to 0000h) reloads the CCP and BDOS from the system tracks and returns to the prompt.
- **CCP behaviour, from `OS2CCP.ASM`:** the prompt is the drive letter and `>`; built-in commands are `DIR`, `ERA`, `TYPE`, `SAVE`, `REN`, `USER`; any other word loads `<WORD>.COM` at 0100h; messages include `NO FILE` and `READ ERROR`. BDOS disk errors print `Bdos Err On X: Bad Sector`, `Select`, or `R/O` (`OS3BDOS.ASM`).
- **Console keys, from `OS3BDOS.ASM`:** Ctrl-C (03h) warm boot, Ctrl-H (08h) backspace, DEL (7Fh) rubout, Ctrl-U/Ctrl-X line delete, Ctrl-R repeat line, Ctrl-E physical end of line, Ctrl-P printer toggle, Ctrl-S stop/start output, Ctrl-Z end of file. Output lines end in CR LF.
- **The Digital Research tools** (PIP, ED, ASM, LOAD, STAT, DDT, DUMP, SUBMIT, XSUB) come from cpm22-b.zip; their use is in the CP/M 2.2 User's Guide (REFERENCES.md).

## Conventions
- The host terminal's Backspace key (DEL, 7Fh) is passed to CP/M as Ctrl-H (08h), so it erases visibly; Enter is CR (0Dh); arrow keys are not part of CP/M and are ignored. Upper and lower case typed as is (the CCP upper-cases commands itself).
- CP/M runs at the speed of the host, not at 2 MHz: a person must never wait on the emulator.
- An image is a plain 256,256-byte file; writes go to the file when the sector is written, so a killed emulator loses nothing already written.

## Done means
- CI on push and pull request: build, tests, clippy, fmt; it downloads the four CPU test programs from their source URL and runs them, and boots a fresh image headless to `A>` and runs outcomes 3–6.
- A release workflow: pushing a `v*` tag builds the linux x86_64 binary and publishes it as a GitHub Release with the CHANGELOG section as notes. The tag matches the Cargo.toml version.
- README gains a CP/M section: make a disk, boot, the key map (Ctrl-C, Backspace, `Ctrl-]`), moving files in and out. CHANGELOG and version move to the next minor version; the release is tagged with it.

## Non-goals
Changing the game or the Space Invaders machine, CP/M 3 / MP/M, the Z80, banked memory, real printer/punch/reader devices (LIST/PUNCH/READER accept and drop output, READER returns Ctrl-Z), disk formats other than the 8" standard one, a GUI window, a debugger beyond CP/M's own DDT, cycle-exact speed.

## Constraints
- The existing Rust workspace: `i8080-core` (CPU and machines, no I/O), `i8080-asm` (the assembler), `i8080-cli` (runner, boot, disk tool, terminal, game). No unsafe. No emulator, assembler or CP/M crates; terminal handling may use one small crate (e.g. crossterm) or std only.
- The Digital Research sources (OS2CCP.ASM, OS3BDOS.ASM, CBIOS.ASM) and tools may be committed (licence in LICENSES.md); the system tracks and the BIOS are built from source by the project's own assembler during the build, and their machine code is never committed.
- The CPU test programs are not committed: the loop fetches them as references and CI downloads them.
- Never commit build output, disk images made by a run, or binaries other than the Digital Research tool files.
