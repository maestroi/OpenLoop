# Goal
`qwenban`, a Sokoban game written in Go, played in a person's terminal over SSH: 100 puzzles from DeepMind's Boxoban set built in, pushed box by box with the keyboard, with undo and restart, from the first puzzle to the last.

## How a person uses it
- `qwenban` opens the level list: levels 1 to 100, arrow keys (or W/S) move the selection, Enter starts the selected level, `q` or Esc quits and leaves the terminal as it was (cursor shown, screen restored).
- In a level the board is drawn with the standard Sokoban characters, one cell per square: `#` wall, `@` player, `+` player on a goal, `$` box, `*` box on a goal, `.` goal, space floor. The status line shows `Level N/100  moves M  pushes P` and the keys: `arrows/WASD move  u undo  r restart  Esc list  q quit`.
- Arrow keys or W A S D move the player one square; walking into a box pushes it one square if the square behind it is floor or a goal; a move into a wall, or a push into a wall or another box, does nothing and counts no move.
- `u` undoes the last move (a push is undone with the box), as many times as there are moves; `r` restarts the level; both keep working after the level is solved.
- When every box is on a goal the status line says `Solved in M moves, P pushes. Enter: next level`; Enter starts the next level (after level 100, back to the list).
- `qwenban --level N` starts level N directly. `qwenban --version` prints the version.
- A level number outside 1–100, or an unknown flag, gives a one-line error and exit code 1, never a panic.

## Success looks like
1. A person plays level 1 from the list to solved with the arrow keys, undoes the last push with `u`, pushes again and sees the solved line; the counters match the moves made.
2. Every built-in level is the Boxoban level it claims to be: level N is puzzle N-1 of `unfiltered/test/000.txt` at the pinned commit (REFERENCES.md), drawn row for row as in the file.
3. Headless, for checks without a terminal: `qwenban --headless --level N --moves <moves>` plays the moves on level N, prints the final board (the level's rows with the standard characters), and as its last line `solved` or `not solved`, exit code 0. Moves are the standard Sokoban letters `l u r d`, either case (upper case = a push, as solutions are usually written; the game works out pushes itself). A letter that is no move gives a one-line error and exit code 1. A move that is blocked does nothing, as in the game.
4. Quitting from the list or from a level leaves the terminal exactly as it was; a terminal resized while playing redraws the board.

## Facts about the target
- **Sokoban rules** (Sokoban Wiki, REFERENCES.md): the player moves up, down, left or right; walking into a box pushes it if the square behind it is free (floor or goal); boxes are never pulled; a level is solved when every box is on a goal.
- **Level characters** (Sokoban Wiki): `#` wall, `@` player, `+` player on goal, `$` box, `*` box on goal, `.` goal, space floor.
- **Solution letters** (Sokoban Wiki): `u d l r` for the four directions; upper case marks a push; a solution is still correct in all lower case.
- **Boxoban** (its README, REFERENCES.md): each puzzle is 10 rows of 10 characters with `#` walls, `@` the player, `$` boxes and `.` goals, exactly four boxes and four goals; a file holds 1000 puzzles, each after a header line `; N` (N from 0). The game ships the first 100 puzzles of `unfiltered/test/000.txt`, downloaded from the pinned URL in REFERENCES.md and built into the binary.

## Conventions
- Moves read and printed as `l u r d` letters, upper case for pushes.
- Arrow keys and W A S D for movement; the screen is redrawn in place (alternate screen), not scrolled.

## Done means
- CI on push and pull request (GitHub Actions): `go build`, `go vet`, `go test ./...`, `gofmt -l` empty, and the headless outcome above on a few levels.
- A release: pushing a `v*` tag builds the linux amd64 binary and publishes a GitHub Release with the CHANGELOG section as notes; `qwenban --version` prints the tag's version. This goal ends with version 0.1.0.
- README: install, the keys, the headless mode, where the levels come from and their licence.

## Non-goals
Saving progress, loading other level files, a solver or hints, sound, mouse, colours beyond what the terminal shows by default, level editing.

## Constraints
- Go 1.27, built with `go build -o qwenban .` at the repo root. Standard library only, plus `golang.org/x/term` for raw terminal mode if needed.
- The Boxoban file is Apache-2.0: ship its LICENSE next to the levels and name the source in the README.
- Never commit build output or binaries.
