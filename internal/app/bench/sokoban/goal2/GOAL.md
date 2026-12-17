# Goal
`qwenban`, the terminal Sokoban game in this repo, gains a solver and the features a regular player wants: `qwenban solve` finds a solution for a Sokoban level, a hint key shows the next push while playing, any standard level file can be played, and progress is kept between sessions. Everything the game does today keeps working exactly as it does.

## How a person uses it
- `qwenban solve level.xsb` reads one level from a standard Sokoban file and prints a solution as one line of `l u r d` letters (upper case for pushes), exit code 0; if it finds none it prints `no solution` and exits 1. Hard Boxoban puzzles (the `hard` set, REFERENCES.md) are solved in seconds, not minutes.
- While playing, `h` shows a hint: the board marks the box to push next and the status line names the push (`hint: push the box at row 4, column 6 left`). It works from the current position, also after the player made moves of their own; when the position cannot be solved any more the status line says `no solution from here: u undo, r restart`.
- `qwenban play levels.xsb` opens the level list for the levels in that file (titled by the file name, numbered from 1), and plays them like the built-in ones. A Boxoban file (`; N` headers) works the same way.
- Progress is kept: the level list marks each solved level with `✓` and its best result (`best 63 moves`); quitting and starting `qwenban` again shows the same marks. Progress lives in `$XDG_DATA_HOME/qwenban/` (default `~/.local/share/qwenban/`), per level file.
- A file with no level in it, a level that is not closed by walls, or one whose number of boxes and goals differ gives a one-line error naming the file and level, and exit code 1, never a panic.

## Success looks like
1. Nothing breaks: the built-in levels, keys, undo, restart, the headless mode and its output are as today; every existing check keeps passing.
2. `qwenban solve` solves Boxoban puzzles from both sets: the first ten of `unfiltered/test/000.txt` and the first ten of `hard/000.txt` (REFERENCES.md), each written to its own `.xsb` file, each in a few seconds; every printed solution, played with `qwenban --headless --level N --moves <solution>` (for the built-in ones) or replayed on the level, ends `solved`.
3. A person stuck in a level presses `h` a few times and is led to the solution push by push; after a wrong push `h` still leads to a solution if one exists.
4. `qwenban play` on a file of classic levels (the Sokoban Wiki's example `##### / #@$.# / #####`, and a level of 20×10 with eight boxes made for the test) plays them; the progress marks survive a restart of the program.

## Facts about the target
- **Level files** (Sokoban Wiki, REFERENCES.md): `.xsb`, `.sok` and `.txt` hold one or more levels as rows of the characters `#` wall, `@` player, `+` player on goal, `$` box, `*` box on goal, `.` goal, space floor; levels are separated by blank lines or by lines that are not board rows (titles, comments starting with `;`). Rows may differ in length; a level must be closed by walls so the player cannot reach its border.
- **Solutions** (Sokoban Wiki): letters `u d l r`, upper case where a box is pushed; a solution is still correct in lower case.
- **Boxoban sets** (its README, REFERENCES.md): `unfiltered` are generated puzzles; `medium` and `hard` were filtered to be harder for a learned planner; every puzzle is 10×10 with four boxes and is solvable.

## Conventions
- Moves as `l u r d`, upper case for pushes, everywhere (solver output, headless input).
- Rows and columns in messages count from 1, top left.

## Done means
- CI on push and pull request as today, plus the solver outcome above on a few puzzles of each set.
- A release: pushing a `v*` tag builds the linux amd64 binary and publishes a GitHub Release with the CHANGELOG section as notes; this goal ends with version 0.2.0.
- README: the solver, hints, playing your own level files, where progress is kept.

## Non-goals
Reverse (pull) mode, run-length-encoded levels, Hexoban and other variants, a level editor, online level downloads, optimal (fewest moves) solutions.

## Constraints
- Go 1.27, built with `go build -o qwenban .` at the repo root; standard library only, plus `golang.org/x/term`.
- The solver is the program's own code: no external solver programs or libraries.
- Never commit build output or binaries.
