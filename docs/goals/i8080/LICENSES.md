# Test program sources and licences

## CP/M CPU test programs: TST8080, 8080PRE, CPUTEST, 8080EXM (and their sources)
- Source: https://altairclone.com/downloads/cpu_tests/ ("8080 CPU test programs that run under CP/M").
- Authors: TST8080 by Microcosm Associates (1980); CPUTEST by SuperSoft Associates (1981, Diagnostics II); 8080PRE and 8080EXM by Ian Bartholomew and Frank Cringles (8080EXM modified with the correct result CRCs).
- Licence: none stated at the source. They are distributed freely as historical diagnostics and used by many open-source 8080 emulators as test fixtures.
- Use here: test inputs only. They are run inside the emulator and never linked into it or shipped with it. They are **not committed**: the loop fetches them as references and CI downloads them from the URL above.

## The game
Written for this project in 8080 assembly, under the project's own licence. No Space Invaders (Taito/Midway) ROM or graphics are used.
