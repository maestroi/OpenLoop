# References

- https://raw.githubusercontent.com/chip-8/chip-8-database/6952c3f7441c8dbbdb3cd6e2383a1f4a85cd57cc/README.md — how to look a ROM up: SHA-1 → index → program → ROM object → platform and quirks; the platforms list is most-desired first.
- https://raw.githubusercontent.com/chip-8/chip-8-database/6952c3f7441c8dbbdb3cd6e2383a1f4a85cd57cc/database/sha1-hashes.json — SHA-1 to program index.
- https://raw.githubusercontent.com/chip-8/chip-8-database/6952c3f7441c8dbbdb3cd6e2383a1f4a85cd57cc/database/programs.json — programs and their ROMs: title, authors, release, platforms, quirkyPlatforms, tickrate, colors, keys.
- https://raw.githubusercontent.com/chip-8/chip-8-database/6952c3f7441c8dbbdb3cd6e2383a1f4a85cd57cc/database/platforms.json — each platform's settings and default tickrate.
- https://raw.githubusercontent.com/chip-8/chip-8-database/6952c3f7441c8dbbdb3cd6e2383a1f4a85cd57cc/database/quirks.json — what each setting does when true and when false.
- https://raw.githubusercontent.com/chip-8/chip-8-database/6952c3f7441c8dbbdb3cd6e2383a1f4a85cd57cc/schemas/programs.json — field meanings: colors.pixels order, keys (16 added = second keypad), quirkyPlatforms.
- https://raw.githubusercontent.com/chip-8/chip-8-database/6952c3f7441c8dbbdb3cd6e2383a1f4a85cd57cc/LICENSE — MIT (the program descriptions are the original authors').
- https://raw.githubusercontent.com/JohnEarnest/Octo/gh-pages/docs/Manual.md — Octo's syntax for every instruction (for the disassembly) and its debugger keys i, o, u, l.
- https://raw.githubusercontent.com/JohnEarnest/chip8Archive/master/Readme.md — the archive is CC0.
- https://raw.githubusercontent.com/JohnEarnest/chip8Archive/master/roms/snake.ch8 — Snake ROM (in the database as superchip).
- https://raw.githubusercontent.com/JohnEarnest/chip8Archive/master/src/snake/snake.8o — its source: how it starts and steers.
- https://raw.githubusercontent.com/JohnEarnest/chip8Archive/master/src/snake/snake.gif — what Snake looks like.
- https://raw.githubusercontent.com/JohnEarnest/chip8Archive/master/roms/outlaw.ch8 — Outlaw ROM (in the database as modernChip8).
- https://raw.githubusercontent.com/JohnEarnest/chip8Archive/master/src/outlaw/outlaw.8o — its source header: ASWD move, E fires.
- https://raw.githubusercontent.com/JohnEarnest/chip8Archive/master/src/outlaw/outlaw.gif — what Outlaw looks like.
- https://raw.githubusercontent.com/JohnEarnest/chip8Archive/master/roms/superneatboy.ch8 — Super NeatBoy ROM (in the database as xochip, wrap false).
- https://raw.githubusercontent.com/JohnEarnest/chip8Archive/master/src/superneatboy/superneatboy.8o — its source header: A/D move, E jumps.
- https://raw.githubusercontent.com/JohnEarnest/chip8Archive/master/src/superneatboy/superneatboy.gif — what Super NeatBoy looks like.
