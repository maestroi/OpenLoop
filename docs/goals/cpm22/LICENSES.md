# Test program sources and licences

## CP/M CPU test programs: TST8080, 8080PRE, CPUTEST, 8080EXM (and their sources)
- Source: https://altairclone.com/downloads/cpu_tests/ ("8080 CPU test programs that run under CP/M").
- Authors: TST8080 by Microcosm Associates (1980); CPUTEST by SuperSoft Associates (1981, Diagnostics II); 8080PRE and 8080EXM by Ian Bartholomew and Frank Cringles (8080EXM modified with the correct result CRCs).
- Licence: none stated at the source. They are distributed freely as historical diagnostics and used by many open-source 8080 emulators as test fixtures.
- Use here: test inputs only. They are run inside the emulator and never linked into it or shipped with it. They are **not committed**: the loop fetches them as references and CI downloads them from the URL above.

## CP/M 2.2 (Digital Research): sources and tools
- Source: the Unofficial CP/M Web Site, http://www.cpm.z80.de/ (cpm2-plm.zip: original CP/M 2.2 source; cpm22-b.zip: CP/M 2.2 distribution tools; 22srcimg.zip: 8" disk images).
- Licence: granted 7 July 2022 by Bryan Sparks for DRDOS, Inc., successor in interest of Digital Research (http://www.cpm.z80.de/license.html): "a right to use, distribute, modify, enhance, and otherwise make available in a nonexclusive manner CP/M and its derivatives." This replaces the 2001 grant that limited distribution to that site.
- Use here: OS2CCP.ASM, OS3BDOS.ASM and CBIOS.ASM may be committed and are assembled by the project's own assembler (the CCP and BDOS with changed ORG addresses, a modification the grant allows). The .COM tools may be committed and are written onto new disk images. Keep this file with the repo.

## The BIOS
Written for this project in 8080 assembly, following Digital Research's CBIOS.ASM skeleton and the CP/M 2.2 Alteration Guide, under the project's own licence.
