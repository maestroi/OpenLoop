# Sokoban bench: a repeatable project for measuring OpenLoop

## Why
CHIP-8 and the 8080 are too heavy to rerun after every change to the loop (a goal takes most of a day, checks take
minutes each). We want a full project — empty repo to two released goals — that is small enough to run in a few hours,
hard enough to show bottlenecks (slow roles, reverts, slow checks, done-gate time), and that exercises the features we
keep adding (play/look on a terminal program, ux play tests, tickets, TRY-IT, the done gate, the PR → merge → tag → queue
path). Runs are started by hand, after a loop change, to see whether it made runs faster without worse output.

## Goals / non-goals / anti-goals
- Goal: the same starting point every run; one comparable record per run; a score that can go up, not only pass/fail.
- Goal: the whole lifecycle in one run: bootstrap, two goals, PR, merge, tag, release, queue.
- Non-goal: a dashboard for comparing runs (a `compare` table first), automatic scheduling, other bench projects.
- Anti-goal: a bench that measures endpoint contention instead of the loop; a bench the loop can game (the score comes
  from our own checker, never from the project's checks).

## Approaches considered
1. Lox interpreter (Crafting Interpreters test suite as the score). Clean score, but Qwen has seen a lot of Lox; tests
   memory more than the loop; little ux.
2. **Sokoban in the terminal (picked).** A game, so play/look/ux/TRY-IT are exercised; no CPU, so about a third of a
   CHIP-8 run; a solver in goal 2 gives a graded score.
3. CHIP-8 core re-run. Rejected: what we are trying to get away from.

## Decided
- **Project:** new repo `maestroi/QwenBan`, Go standard library only (fast builds; qwenchip-8's Rust `target/` is 2.6 GB).
- **Levels:** DeepMind Boxoban (Apache-2.0, 10×10, four boxes, all solvable, no solutions shipped). Goal 1 uses ~100
  `medium` levels built into the binary; goal 2 scores the solver on the first 100 `hard` levels.
- **Goal 1 → v0.1.0:** playable game: level select, WASD/arrows, `u` undo, `r` restart, moves/pushes counter, a headless
  `--replay <moves> <level>` for checks; CI, release, TRY-IT.
- **Goal 2 → v0.2.0 (queued):** `solve` command and an in-game hint, loading standard `.xsb` files, saved progress.
- **The harness may merge, in this repo only.** A bench-only setting in QwenBan's project env lets the loop's goal
  queue merge its own PR when the goal is met (squash-free merge of exactly the reviewed head). No other project ever
  gets it; the default stays "only a person merges".
- **Endpoint:** the bench uses `qwen4` (qwenchip-8's endpoint) and refuses to start while another loop uses that endpoint.
  qwen8080 uses `qwen4-desk`, so it is not affected. The endpoint is recorded in each run.
- **Started by hand:** `openloopctl bench run sokoban [--runs N]`, run as its own systemd user unit so it survives logout.

## How a run works
1. **Reset** (`openloopctl bench reset sokoban`): on GitHub force `main` to the `bench-base` tag (README, licence,
   `.gitignore`), delete every other branch, close open PRs, delete `v*` tags and releases; on the VM delete the project
   folder and clone fresh (no `.git/openloop-*` state carries over), reset the project env, queue goal 2 again.
2. **Run:** start goal 1; when it is met the harness merges its PR, the queue tags v0.1.0 and starts goal 2; the run ends
   when goal 2 is met and merged, or after an 8-hour budget (recorded as `timeout` with the partial score).
3. **Score** the final `main` with our own scorer in `bench/sokoban/` (never copied into the project):
   - goal 1: replay ~100 solutions (generated once by us, stored with the bench) through `--replay`; an independent
     ~50-line move checker confirms each result. Score = levels the game reports solved and the checker agrees.
   - goal 2: run `solve` on the 100 hard levels, 10 s each; replay each answer through the independent checker.
     Score = levels solved correctly in time.
4. **Record** `bench/runs/<date>-<rev>-<n>.json`: OpenLoop rev, model ladder, endpoint, hash of both goal files and the
   level files; wall time per goal; time per role; greens, failed, reverts, leads, splits (the existing `scoreboard`);
   time in checks and in the done gate (`openloop-check-runs.jsonl`); tokens (`openloop-metrics.jsonl`); both scores;
   outcome (`done` / `timeout`).
5. **Compare** (`openloopctl bench compare`): one table row per run (rev, run, wall, g1, g2, reverts, checks, done-gate,
   scores). Models vary run to run, so compare medians of a few runs per revision.

## Files
- `bench/sokoban/goal1/GOAL.md`, `REFERENCES.md`; `bench/sokoban/goal2/…` (written with the refine-goal skill).
- `bench/sokoban/levels/` (pinned Boxoban files + Apache-2.0 licence), `solutions/` (ours), `score.py` or a Go scorer,
  `check.py` (independent move checker).
- `openloopctl`: `bench reset|run|compare`.
- Loop: the bench-only auto-merge in the goal queue; the endpoint guard.

## Left to the builder
Exact JSON field names; whether the scorer is Go (`openloop bench-score`) or a script; how the 100 medium levels are
picked (first 100 of `medium/valid/000.txt` is fine); the solver used to make the goal-1 solutions (any; they are checked
by the move checker before they are stored).
