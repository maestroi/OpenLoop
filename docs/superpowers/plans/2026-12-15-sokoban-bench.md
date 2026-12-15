# Sokoban Bench Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A repeatable bench project (`qwenban`, Sokoban in Go) that OpenLoop can reset, run end to end over two goals, score with its own checker, and record per run for comparison.

**Architecture:** Everything lives in the `openloop` binary (package main, like `sst` and `score`): the bench assets are embedded with `go:embed`, `openloop bench reset|run|score|compare` does the work, `openloopctl bench …` passes through (and runs `bench run` under `systemd-run --user`). The only change to the loop itself is a bench-only auto-merge step in the web service's `advanceQueue`, keyed on the project's env and a QwenBan-only token file.

**Tech Stack:** Go (stdlib), `gh` CLI, git, systemd user units.

**Spec:** `docs/superpowers/specs/2026-12-15-sokoban-bench-design.md`

## Global Constraints
- Project name `qwenban`, repo `git@github.com:maestroi/QwenBan.git`, ladder `qwen4/qwen4-35b-a3b` (endpoint `qwen4`).
- Auto-merge only when the project env has `OPENLOOP_BENCH_AUTOMERGE=1` **and** the token file `~/.config/openloop/keys/<name>.gh-token` exists; every other project keeps "only a person merges". The token is never logged, never put in a project env, never passed to a loop or session.
- The bench refuses to start while another active project uses the same provider (the existing `controller.start` endpoint guard; slot limit 1).
- Levels: Boxoban, pinned commit, Apache-2.0 licence shipped next to them. Goal 1 = first 100 levels of `unfiltered/test/000.txt`; goal 2 score = first 100 levels of `hard/000.txt`, 10 s per level.
- Run budget 8 h; outcome `done` or `timeout`. Records go to `~/.config/openloop/bench/runs/<YYYY-MM-DD-HHMM>-<rev>-<n>.json` on the VM (not the repo: `deploy.sh` rsyncs the source tree and would clobber it). *(Deviation from the spec's `bench/runs/`, for that reason.)*
- The score comes only from the bench's own checker; nothing from `bench/` is copied into the project.
- Never `git commit -a`; commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus
- A run while qwenchip-8 is active on `qwen4` → `bench run` must refuse with the endpoint-busy message, not wait forever or start anyway (Task 6 test).
- Auto-merge on a project without the env flag or without the token file → must never merge (Task 3 test).
- A project binary that hangs on `--moves` or `solve` → the scorer must kill it at its timeout and count the level as unsolved (Task 4 test).
- A `solve` answer that is wrong (moves into a wall, leaves a box off target) → unsolved, even if the program says solved (Task 4 test).
- Reset while the qwenban loop is running → stop it first, then reset; never delete the folder under a live loop (Task 6 test).

---

### Task 1: Bench assets and the independent Sokoban checker

**Files:**
- Create: `bench/sokoban/levels/unfiltered-test-000.txt`, `bench/sokoban/levels/hard-000.txt`, `bench/sokoban/levels/LICENSE` (download from `https://raw.githubusercontent.com/google-deepmind/boxoban-levels/<pinned sha>/…`; record the sha in `bench/sokoban/levels/SOURCE`)
- Create: `bench.go`
- Test: `bench_test.go`

**Interfaces:**
- Produces: `//go:embed bench/sokoban` → `var benchFS embed.FS`; `func boxobanLevels(text string) []string` (each level as 10 newline-joined rows, header lines `; N` dropped); `func sokobanSolved(level, moves string) (bool, error)`.

- [ ] **Step 1: Pin and download the levels.** `gh api repos/google-deepmind/boxoban-levels/commits/master --jq .sha` → write it to `SOURCE`; download the two files and `LICENSE` at that sha.
- [ ] **Step 2: Write the failing tests**

```go
func TestBoxobanLevels(t *testing.T) {
	ls := boxobanLevels(mustRead(t, "bench/sokoban/levels/unfiltered-test-000.txt"))
	if len(ls) != 1000 || strings.Count(ls[0], "\n") != 9 || strings.Count(ls[0], "$") != 4 || strings.Count(ls[0], ".") != 4 {
		t.Fatalf("levels=%d first=%q", len(ls), ls[0])
	}
}
func TestSokobanSolved(t *testing.T) {
	lvl := "#####\n#@$.#\n#####"
	for moves, want := range map[string]bool{"r": true, "R": true, "": false, "l": false} {
		got, err := sokobanSolved(lvl, moves)
		if err != nil || got != want { t.Errorf("%q: %v %v", moves, got, err) }
	}
	if _, err := sokobanSolved(lvl, "rr"); err == nil { t.Error("pushing a box into a wall must be an error") }
	if _, err := sokobanSolved(lvl, "x"); err == nil { t.Error("unknown move letter must be an error") }
}
```

- [ ] **Step 3: Run** `go test -run 'TestBoxobanLevels|TestSokobanSolved' .` → FAIL (undefined).
- [ ] **Step 4: Implement** in `bench.go`. Moves are LURD letters, case-insensitive (upper case = push in the usual notation, but the checker derives pushes itself). Walking into a wall is an error; pushing a box into a wall or box is an error. Solved = every `$` cell is on a `.` (also handle `*` box-on-goal and `+` player-on-goal in input).
- [ ] **Step 5: Run** → PASS. **Commit** `bench/sokoban/levels bench.go bench_test.go` — "bench: Boxoban levels and an independent Sokoban move checker".

### Task 2: Reference solutions for goal 1

**Files:**
- Create: `bench_solve_test.go` (solver + generator, test-only), `bench/sokoban/solutions.txt` (100 lines: `<index> <LURD>`)

**Interfaces:**
- Consumes: `boxobanLevels`, `sokobanSolved`.
- Produces: `bench/sokoban/solutions.txt`; `func benchSolutions() map[int]string` in `bench.go` (parses the embedded file).

- [ ] **Step 1: Write the failing test** `TestBenchSolutionsSolve`: for each of the first 100 levels of `unfiltered-test-000.txt`, `benchSolutions()[i]` exists and `sokobanSolved(level, moves)` is true.
- [ ] **Step 2: Run** → FAIL.
- [ ] **Step 3:** In `bench_solve_test.go`, a BFS over (box set, normalised player region) states with push moves, rebuilt into LURD walking paths; `TestGenerateBenchSolutions` runs only with `BENCH_GEN=1` and writes `solutions.txt`. Add `benchSolutions()` to `bench.go`.
- [ ] **Step 4:** `BENCH_GEN=1 go test -run TestGenerateBenchSolutions .` then `go test -run TestBenchSolutionsSolve .` → PASS (all 100).
- [ ] **Step 5: Commit** — "bench: reference solutions for the first 100 Boxoban test levels".

### Task 3: Bench-only auto-merge in the goal queue

**Files:**
- Modify: `goalqueue.go` (`advanceQueue`, new `benchMerge`)
- Test: `goalqueue_test.go`

**Interfaces:**
- Produces: `var mergePR = func(repo, ghRepo, branch, head, token string) error` (runs `gh pr ready <branch> --repo <gh>` then `gh pr merge <branch> --repo <gh> --merge --match-head-commit <head>` with `GH_TOKEN=<token>` in the command's env only); `func (c *controller) benchMerge(name string, env map[string]string) bool`.

- [ ] **Step 1: Write the failing test** `TestBenchAutoMerge`, built like `TestGoalQueueAdvance` (DONE committed, recorded goal branch, `prMerged` stubbed false, `mergePR` stubbed to record calls):
  - no `OPENLOOP_BENCH_AUTOMERGE` → `advanceQueue()` makes no `mergePR` call;
  - flag set, no token file → no call;
  - flag set + `keys/<name>.gh-token` → exactly one call with `head == gitHead(repo)` and the token's contents;
  - flag set + token, **empty queue** (last goal) → still merges, and nothing starts (tagging the last goal is the bench runner's job, Task 6);
  - project active → no call.
- [ ] **Step 2: Run** `go test -run TestBenchAutoMerge .` → FAIL.
- [ ] **Step 3: Implement.** In `advanceQueue`, before the `len(q) == 0` skip: for a stopped project on its recorded branch with `HEAD:DONE`, not yet merged, call `c.benchMerge`; audit `bench-merge <branch>`. Token read from `c.keyPath(name)+".gh-token"`, trimmed; never logged.
- [ ] **Step 4: Run** `go test ./...` → PASS.
- [ ] **Step 5: Commit** — "goals: a bench project with its own token may merge its finished goal's PR".

### Task 4: Scorer

**Files:**
- Modify: `bench.go`
- Test: `bench_test.go`

**Interfaces:**
- Consumes: `boxobanLevels`, `sokobanSolved`, `benchSolutions`.
- Produces: `type benchScore struct{ Replay, Solve, Of int }`; `func scoreQwenban(bin string, replayTimeout, solveTimeout time.Duration) benchScore`; `func buildQwenban(repo string) (bin string, err error)` (`go build -o <tmp>/qwenban .` in the repo).

The scorer uses the interface the goal files fix (Task 5):
- goal 1: `qwenban --headless --level <N> --moves <LURD>` prints a line `solved` or `not solved`, exit 0. Counts when the program says `solved` and `sokobanSolved` agrees. Level N = 1-based index into the built-in set.
- goal 2: `qwenban solve <file.xsb>` prints one line of LURD moves, exit 0. The scorer writes each hard level to a temp `.xsb`. Counts when `sokobanSolved(level, output)` is true within `solveTimeout`.

- [ ] **Step 1: Write the failing test** `TestScoreQwenban` with a stub `qwenban` shell script in `t.TempDir()`:
  - `--moves` case answers `solved` for levels 1–3 only (and lies `solved` for level 4 with a wrong solution: it must not count);
  - `solve` case prints the correct moves for a 1-level hard fixture, wrong moves for another, and `sleep 5` for a third with `solveTimeout=200ms`;
  - assert `Replay == 3`, `Solve == 1`, and the whole call returns in under 2 s.
- [ ] **Step 2: Run** → FAIL.
- [ ] **Step 3: Implement** with `exec.CommandContext` and per-call timeouts; levels and solutions from `benchFS`; `scoreQwenban` takes test hooks via unexported package vars for the level sets (so the test can use small fixtures).
- [ ] **Step 4: Run** → PASS. **Commit** — "bench: score a qwenban build with the bench's own checker".

### Task 5: The two goal files

**Files:**
- Create: `bench/sokoban/goal1/GOAL.md`, `REFERENCES.md`; `bench/sokoban/goal2/GOAL.md`, `REFERENCES.md`

- [ ] **Step 1:** Write both with the `refine-goal` skill (its GOAL shape and checklist). Goal 1: terminal Sokoban `qwenban` in Go (stdlib only, `go build -o qwenban .` at the repo root), the 100 built-in levels downloaded from the pinned Boxoban URL, level select, WASD/arrows, `u` undo, `r` restart, moves/pushes counter, quit leaves the terminal clean, the exact headless line from Task 4, CI + `v0.1.0` release + README. Goal 2: `qwenban solve <file.xsb>` (exact output from Task 4), in-game hint key, loading standard `.xsb` files (`qwenban play <file.xsb>`), progress saved between runs, `v0.2.0`. Neither goal mentions the bench, the scorer, or time limits beyond "a hard Boxoban level in seconds".
- [ ] **Step 2:** Check each against the skill's table; confirm the Task 4 interface lines appear verbatim.
- [ ] **Step 3: Commit** — "bench: the two Sokoban goals".

### Task 6: `openloop bench reset|run|score|compare`

**Files:**
- Create: `bench_cmd.go`
- Modify: `main.go` (dispatch `bench` like `score`), `openloopctl` (`bench)` case: `run` → `systemd-run --user --unit openloop-bench-<project> "$HOME/.local/bin/openloop" bench run …`, others exec directly)
- Test: `bench_cmd_test.go`

**Interfaces:**
- Consumes: `controller` (`readEnv`, `setEnv`, `isActive`, `stop`, `start`, `connect`, `projDir`, `keyPath`), `tagMergedGoal`, `scoreOf`, `readMetrics`/`summarizeMetrics`, `readCheckRuns`, `buildQwenban`, `scoreQwenban`.
- Produces: `type benchRun struct` (JSON: `rev, run, started, ended, outcome, ladder, endpoint, goalHash, levelsHash, wallSecs, goalSecs [2]int64, doneGateSecs, checkSecs, greens, failed, reverts, leads, splits, tokens, roles []roleStat, replay, solve, of`); `func (c *controller) benchReset(name string) error`; `func (c *controller) benchRun(name string, runs int, budget time.Duration) error`; `func benchCompare(dir string) string`.

- [ ] **Step 1: Write the failing tests:**
  - `TestBenchResetStopsFirst`: fake `Sys` with the project active; `benchReset` must call `stop` before touching the repo folder, and with GitHub calls stubbed (`var benchGH = func(token string, args ...string) (string, error)`) must list+delete non-`main` branches, close open PRs, delete `v*` tags and releases, then force-push a fresh `main` holding only goal 1's files (fixed author/date `2026-01-01T00:00:00Z`, so the commit hash is the same every reset), reclone, clear `OPENLOOP_GOAL`/`OPENLOOP_GOAL_BRANCH`, and leave exactly one queued goal (`01-goal2`).
  - `TestBenchRunRefusesBusyEndpoint`: another active project on provider `qwen4` → `benchRun` returns the endpoint-busy error before any reset.
  - `TestBenchRecordFromLog`: a fixture `openloop.log` (two `DONE claimed` / `goal met` pairs, greens, one revert, one lead), `openloop-check-runs.jsonl` with `secs`, metrics jsonl → the `benchRun` fields (goal seconds from the start to each `goal met`, done-gate seconds summed from `DONE claimed` to `goal met`, check seconds summed).
  - `TestBenchCompare`: two record files → a table with header `rev run wall g1 g2 reverts checks done-gate replay solve` and one row each, sorted by start time.
- [ ] **Step 2: Run** `go test -run 'TestBench' .` → FAIL.
- [ ] **Step 3: Implement.** `benchRun` loop per run: guard (endpoint) → `benchReset` → `start` → poll every minute until: last goal's branch has DONE and its PR is merged (then `tagMergedGoal` with the project's SSH env, `buildQwenban` + `scoreQwenban` on the merged `main`, outcome `done`), or the budget runs out (stop the loop, score whatever `main` builds, outcome `timeout`) → write the record → next run. The bench's `controller` is built like `runServe` builds it (`CfgDir`, `Slots` from `OPENLOOP_SLOTS`, `Sys: systemctlUser`).
- [ ] **Step 4: Run** `go test ./...` and `gofmt -l .` (only files of this plan) → PASS / clean.
- [ ] **Step 5: Commit** — "bench: reset, run, score and compare the Sokoban bench".

### Task 7: Set up QwenBan and do the first run

- [ ] **Step 1 (user):** create the GitHub repo `maestroi/QwenBan` (public, empty); create a fine-grained token limited to that repo with Contents: read/write and Pull requests: read/write; on the VM: `install -m 600 /dev/stdin ~/.config/openloop/keys/qwenban.gh-token` and paste it.
- [ ] **Step 2:** add the project from the dashboard (name `qwenban`, remote `git@github.com:maestroi/QwenBan.git`, ladder `qwen4/qwen4-35b-a3b`), add its deploy key with write access, press Connect; then add the line `OPENLOOP_BENCH_AUTOMERGE=1` to `~/.config/openloop/projects/qwenban.env`.
- [ ] **Step 3:** deploy (`deploy/deploy.sh`), then on the VM `openloopctl bench reset qwenban` and check: GitHub `main` has one commit with goal 1's files, the queue has `01-goal2`, the project is stopped.
- [ ] **Step 4:** when qwenchip-8 is idle, `openloopctl bench run qwenban --runs 1`; check after the first hour that the loop is on goal 1 and `systemctl --user status openloop-bench-qwenban` is running.
- [ ] **Step 5:** after it ends, `openloopctl bench compare` shows one row with both scores; report the row to the user.
