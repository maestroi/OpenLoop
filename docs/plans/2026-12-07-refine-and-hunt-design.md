# Refine + bug-hunt modes for openloop

Goal: when PLAN.md is exhausted, keep working toward "fully playable" (all hardware test ROMs pass AND desktop renders a real game), then hunt bugs.

## Design

Driver (main.go):
- When PLAN.md has no unchecked increments, spawn a refinement session:
  prompt = "PLAN is done. Goal: all hardware test ROMs pass AND desktop renders a real game. Rewrite PLAN.md with the remaining increments needed to reach that goal, then stop."
- If PLAN.md is still empty after a refinement round, spawn a bug-hunt session:
  prompt = "Run cargo test --workspace and the hardware test ROMs. Fix failures, commit, mark done."
- Stop when goal met (PLAN.md empty after a round) or N rounds (default 10) reached.

Sessions rewrite PLAN.md themselves; driver only detects empty plan and dispatches.

Failure handling: unchanged (maxFailures=3, test failure stops).

Testing: unit-test empty-plan detection; manual run against CaveNes.
