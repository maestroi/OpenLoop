# References

Everything from the last goal's REFERENCES.md still applies (Pan Docs pages, Blargg cpu_instrs / instr_timing, Gameboy Doctor, dmg-acid2, Libbet). New for this goal:

- https://gbdev.io/pandocs/MBC5.html — MBC5 registers: 9-bit ROM bank, bank 0 selectable, RAM banks $00–$0F, RAM enable.
- https://gbdev.io/pandocs/MBC3.html — MBC3 registers: 7-bit ROM bank, RAM bank / clock register select, latch (clock not emulated here).
- https://gbdev.io/pandocs/The_Cartridge_Header.html — cartridge type names ($0147) incl. the BATTERY types; RAM size codes ($0149).
- https://gbdev.io/pandocs/OAM_DMA_Transfer.html — $FF46, source/destination, 160 M-cycles, what the CPU can access meanwhile.
- https://gbdev.io/pandocs/Timer_and_Divider_Registers.html — DIV, TIMA, TMA, TAC.
- https://gbdev.io/pandocs/Timer_Obscure_Behaviour.html — DIV-write and TAC-change edge cases, TIMA reload delay (what Mooneye's timer tests check).
- https://raw.githubusercontent.com/retrio/gb-test-roms/master/mem_timing/readme.txt — on which instruction cycle reads/writes happen; multi-ROM reports test by test, then a summary.
- https://raw.githubusercontent.com/retrio/gb-test-roms/master/mem_timing/mem_timing.gb — the multi-ROM (reports over serial SB/SC, see source/common/build_rom.s).
- https://github.com/retrio/gb-test-roms/tree/master/mem_timing/individual — 01-read_timing, 02-write_timing, 03-modify_timing.
- https://raw.githubusercontent.com/Gekkio/mooneye-test-suite/main/README.markdown — pass/fail protocol (Fibonacci 3/5/8/13/21/34 in B–L and over serial; $42 on failure; `LD B, B`), model suffixes (-GS, dmgABC).
- https://raw.githubusercontent.com/Gekkio/mooneye-test-suite/main/LICENSE — MIT.
- https://gekkio.fi/files/mooneye-test-suite/mts-20260714-0944-31510e1/mts-20260714-0944-31510e1.zip — prebuilt test ROMs (sha1 768e70e097b0f34a0fbde12bb46bcf58365696fb); paths inside: `acceptance/…`, `emulator-only/mbc1/…`, `emulator-only/mbc5/…`.
- https://raw.githubusercontent.com/SimonLarsen/tobutobugirl/master/README.md — what Tobu Tobu Girl is; code MIT, assets CC BY 4.0.
- https://raw.githubusercontent.com/SimonLarsen/tobutobugirl/master/LICENSE — MIT (Tangram Games).
- https://raw.githubusercontent.com/SimonLarsen/tobutobugirl/master/game.c — controls: Left/Right move, dash button + direction (KEY_DASH).
- https://raw.githubusercontent.com/gbdev/database/master/entries/tobutobugirl/tobu.gb — the ROM (TOBU, MBC1+RAM+BATTERY, 256 KB, sha1 8a8f3c1f21f903ea5a7df8fc8b0a6aa5a602e150).
- https://raw.githubusercontent.com/gbdev/database/master/entries/tobutobugirl/screenshot1.bmp — what Tobu Tobu Girl looks like.
- https://tangramgames.itch.io/tobutobugirl — the game's own page (screens, how to play).
- https://raw.githubusercontent.com/QuinnPainter/Renegade-Rush/main/README.md — what Renegade Rush is; credits for its third-party assets.
- https://raw.githubusercontent.com/QuinnPainter/Renegade-Rush/main/LICENSE — MIT (code).
- https://raw.githubusercontent.com/QuinnPainter/Renegade-Rush/main/screenshots/title.png — its title screen.
- https://raw.githubusercontent.com/gbdev/database/master/entries/renegade-rush/RenegadeRush.gb — the ROM (RENEGADERUSH, MBC5+RAM+BATTERY, 64 KB, sha1 16a3534909c8c932896ebd12a6745d334a6b3278).
- https://github.com/gbdev/database/tree/master/entries/renegade-rush — more in-game screenshots (1.png, nnLM3+.png, o6puoY.png, iS2_Dv.png).
- https://hh.gbdev.io/game/renegade-rush — Homebrew Hub page (play online, description).
- https://quinnp.itch.io/renegade-rush — the game's own page (controls).
