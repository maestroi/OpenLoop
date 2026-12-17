# References

- https://raw.githubusercontent.com/JohnEarnest/Octo/gh-pages/docs/Manual.md — the Octo assembly language: every statement, directive, macro, `:calc`, strings, SuperChip and XO-Chip statements, `:breakpoint`, `:monitor`, `:assert`.
- https://raw.githubusercontent.com/JohnEarnest/Octo/gh-pages/docs/XO-ChipSpecification.md — the XO-CHIP instruction encodings.
- https://raw.githubusercontent.com/JohnEarnest/c-octo/102994e6166236045a067efa930a88532510e03e/Readme.md — octo-cli's usage and the symbol file format (the `symdemo` example).
- https://raw.githubusercontent.com/JohnEarnest/c-octo/102994e6166236045a067efa930a88532510e03e/src/octo_compiler.h — the reference compiler (MIT): the behaviour the manual leaves open and every error message.
- https://raw.githubusercontent.com/JohnEarnest/c-octo/102994e6166236045a067efa930a88532510e03e/scripts/test_compiler.sh — how the tests are compared: `.ch8` byte for byte, `.err` against standard error with trailing CR ignored.
- https://github.com/JohnEarnest/c-octo/tree/102994e6166236045a067efa930a88532510e03e/tests — the test corpus: 23 programs with reference ROMs, 51 with reference errors.
- https://raw.githubusercontent.com/JohnEarnest/c-octo/102994e6166236045a067efa930a88532510e03e/Makefile — `make cli` builds octo-cli with a C compiler alone.
- https://raw.githubusercontent.com/JohnEarnest/c-octo/102994e6166236045a067efa930a88532510e03e/LICENSE.txt — MIT.
- https://raw.githubusercontent.com/JohnEarnest/c-octo/102994e6166236045a067efa930a88532510e03e/tests/chickenscratch.8o — Chicken Scratch source; builds to the same bytes as `roms/chickenScratch.ch8`.
- https://raw.githubusercontent.com/JohnEarnest/c-octo/102994e6166236045a067efa930a88532510e03e/tests/superneatboy.8o — Super NeatBoy source; builds to the same bytes as `roms/superneatboy.ch8`.
