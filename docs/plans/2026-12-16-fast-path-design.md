# Fast path: one solo session first, the full loop only when it is needed

## Why

The same model on the same card, starting from the same code (Cursor's Sokoban at 2c0321b), 2026-12-16:

| | plain opencode, one session | OpenLoop (cursorban) |
|---|---|---|
| `--level 0`, unknown flag | 2 min | 25 min |
| freeze after Esc | 5 min | 1h00 |
| flicker (full clear every frame) | missed | 1h08 |
| total | 6 min | 1h15, stopped before done |

Before the loop's first fix it had spent ~18 min on setup (PLAN.md 8m, a lead 7m), 7 min writing check scripts, and
5-6 min per tester play plus a QA reopen. The model can do the work; the process is the cost. What the loop adds that a
solo session lacks: an independent judge (checks from ACCEPTANCE.md, a blind tester), so a miss like the flicker is caught.

## Design

At a goal start, after verify.sh and ACCEPTANCE.md are bootstrapped (both cheap, ~2.5 min, and they define "done"
independently of the builder):

1. **Solo.** One builder session gets the goal as a person would give it: GOAL.md, REFERENCES.md, TOOLS.md
   (`openloop play`), "make everything under Success and Done hold; build, test and use it the way a person would; commit
   as you go". Time cap 45 min. It may write DONE.
2. **Judge.** Independent of the solo session, in this order, stopping at the first failure:
   - verify.sh;
   - a check script per ACCEPTANCE.md milestone, written by a separate session that has not seen the solo session
     (today's `[checks]` item);
   - one blind tester play (today's `[ux] Release play`).
3. **Done or fall back.** All pass: release prep and TRY-IT.md as today, then the goal is met. Anything fails, or solo
   hits its cap: the findings go to NOTES.md and the loop continues as today (bootstrap PLAN.md from the code as it now
   is, milestones, testers). The fallback starts from more working code than an empty repo, so it costs less than now.

Nothing else changes: the gate (`goalMet`), the release-after-merge rules, the roles in the fallback.

## Cost and risk

- Best case (small goals, fixing existing code): minutes of solo plus ~15 min of judging, instead of hours.
- Worst case: the 45-min cap is added on top of today's loop. The fallback bounds it.
- A small model in one long session can lose the thread (compaction on a 168K context). The cap and the judge catch it;
  the bench measures how often.
- Untested: building from an empty repo solo (the opencode test only checked and fixed existing code). Goal 1 of the
  Sokoban bench is the test.

## Implementation (small)

- `preflight`: after ACCEPTANCE.md, if `OPENLOOP_FAST=on` and no PLAN.md: run the solo session (`timeoutFor("solo")` = 45 min).
- Then queue, as the only PLAN.md items, `[checks]`, `[ux] Release play`, release prep, try-it; the existing loop runs them.
  A failing check or a tester's `fix:` item puts the loop on its normal path: the lead plans the rest from there.
- Off by default; on per project in its .env.

## How we measure

Bench (Sokoban), `OPENLOOP_FAST=on` vs off, same rev otherwise:
- wall time to goal met, for goal 1 (from empty) and the cursorban start (from Cursor's code);
- person-visible bugs left: the fixed play script (Esc then keys, burst solve, flags, flicker count) on the result;
- how often solo hands over to the fallback, and how much of the fallback's time it saved.

Success: fast-on reaches goal met at least 2x sooner with no more bugs left than fast-off.

## Results

**cursorfast** (2026-12-16, 09a09e7, from Cursor's code at 2c0321b): goal met in **1h25**.

| step | minutes | found |
|---|---|---|
| bootstrap verify.sh, ACCEPTANCE.md, ARCHITECTURE.md | 2.7 | |
| solo session | 15.3 | Esc freeze (fixed at 8 min), `--level 0` and flag errors (12.5 min) |
| check scripts + review + QA | 11.5 | nothing: all six pass |
| release prep + review + QA, reopened, redone | 23.5 | a wrong TRY-IT step (QA, valid) |
| blind tester play | 4.2 | full-screen clear every frame (flicker), no `--help` |
| two fixes with review + QA | 11 | |
| tester re-check + QA on it | 12.2 | nothing (QA alone 8.3) |
| lead + DONE gate | 3.2 | |

The normal loop on the same start had run 1h15 with 9 items open when stopped; plain opencode took 6 min and missed the
flicker and `--help`. Changes from this run (0a0eb3c): the tester plays first, then the check scripts and release prep,
so docs and checks see the final code; no QA on a tester's play in fast mode.

**Bench goal 1 from empty, fast** (2026-12-16, 0a0eb3c): solo 24 min; first play, check scripts and release prep found
nothing; the lead found the flicker; its fix was green at **1h12** (normal loop: done in 3h55). The play script passes on
the result (Esc, burst solve and undo, flag errors with exit 1, one full-screen clear at start). The run then stalled: its
ACCEPTANCE M7 needed a merge and a pushed tag, which the bench only does after DONE. Fixed in 6acb224: no acceptance check
may need a merge, a pushed tag or a published release.
