# Milestone sessions: let each session do as much as fits

Date: 2026-12-11. Baseline: tag `v0.1.0` (da77024).

## Why

The loop slices work so finely that startup and gate overhead eat the run.

- qwenchip-8, h2h goal, 15:57-23:01 UTC on 2026-12-10: 63 increments, **3.3 min average model time each**, 52 green.
  Roles around them: QA 55 runs / 49 min, curate 33, lead 29, tighten 22, review 17, split 11 min, about 160 min of
  overhead against 209 min of increment work. The last greens were "fix the false direction citations" and "add a test
  for behaviour already correct".
- The same goal in one plain opencode session: Cursor Auto in ~5 min, Caveling 2 Mini on a local 4090 (~32 tok/s) in
  ~80 min, both to a working emulator with a green verify.sh.
- The standalone runs also show why gates stay: Caveling bent its own check to pass (threshold 90%, the weaker quirk
  preset for flags, corax+ only "non-blank") and never ran its own TUI, which was broken.

Where the slicing comes from in v0.1.0:
- PLAN bootstrap (`main.go:432`), tighten (`main.go:86`), refine and split prompts all demand "one focused change a
  small model can finish in about 10 minutes (one file or one failing test), never a whole subsystem".
- The lead adds one increment per failing or weak check, every 8 greens, also before the MVP exists.
- Every green pays review + TDD gate + QA; lead every 8 greens.
- A failed or capped session is reset whole (`gitReset(repo, headBefore)`), so a big session that runs out of room
  loses everything it did.

## Goals

- A plan item is a milestone a user can see (ACCEPTANCE.md M1..Mn: "Br8kout plays in the TUI"), not an internal step.
- A session works on its milestone until it is met or its budget (context cap, timeout) runs out; green progress is
  committed as it goes and kept.
- A milestone that does not fit one session continues in the next session, from a handoff note, until it is met.
  This is what makes it scale past CHIP-8 (a NES milestone may take 5-10 sessions; each is still a big step).
- Expensive checks run when they pay off: QA and the lead once per closed milestone, not per green.
- Target on the CHIP-8 h2h goal with qwen4: all milestones green in about 1-2 h, overhead roles under 25% of model time.

## Non-goals

- One session for the whole project.
- Changing models, the role guard, references, tickets, the UI, the consultant or deployment.
- Converting the archived h2h runs; they stay as the v0.1.0 record.

## Anti-goals (a failure even if it runs)

- Gates loosened until checks get gamed (the Caveling pattern): a session must not close its own milestone on a check
  it weakened.
- Committed green progress thrown away because a later step in the same session failed.
- Micro-items coming back through another door (lead, split, refine, tighten).

## Approaches considered

- **A. Gates as today on a bigger change.** One session builds to the milestone, then review/TDD/QA on the whole diff.
  Simple, but a rejection throws away an hour, and a small reviewer judging a whole-emulator diff is weak.
- **B. Milestone sessions that continue across sessions, cheap gates per session, expensive ones per milestone.**
  Chosen (2026-12-11): it keeps progress, scales to bigger projects, and moves QA/lead to where they pay off.
- **C. No gates until the MVP.** Fastest, but it is exactly what Caveling did to its own check.

## Design

### Plan items

- PLAN bootstrap writes one `- [ ]` item per ACCEPTANCE.md milestone, in milestone order, each naming the milestone id
  and the command that proves it: `- [ ] M5 Br8kout plays in the TUI (check: <command>)`. The first item is the walking
  skeleton (M1/M2-style: builds, runs end to end).
- Prompts lose the "one file / one failing test / ~10 minutes" sizing everywhere (bootstrap, tighten, refine, split,
  lead). New sizing rule: "one milestone a user can see; a session works on it until met; it may take several sessions".
- Fix items: after a milestone closes, the lead may add small `- [ ] fix: ...` items for a failing or weak check, as
  today. These are the only small items. They go through the same session path and simply finish fast.
- Tighten no longer splits; it only merges duplicates (or is dropped, builder's call).
- Every milestone item names a command the loop can run. Where ACCEPTANCE.md only has a human check ("a person
  plays Br8kout"), the item uses the headless proxy, and the existing `[ux]` item after the milestone group has a
  tester run the real frontend (that is what would have caught Caveling's broken TUI). (Call made while writing this.)

### The session

- Same `increment` session, new prompt: work toward this milestone; after each step that leaves ./verify.sh green,
  commit it (small commits); stop when the milestone's check passes, and say so; if you are running out of room, stop
  at a green commit. Context/handoff notes as today (NOTES.md, DIRECTION.md, LESSONS.md, HINTS.md).
- Budget: the existing context cap (90k) and a longer timeout (incrementTimeout 20 min -> about 60 min; builder tunes).
  Reaching the cap or timeout is the normal end of a long milestone, not a failure.

### When a session ends

1. **Keep what is green.** Run verify.sh on HEAD. If red, reset to the newest session commit whose tree passes
   verify.sh (try HEAD~1 .. a few back, then `headBefore`). Uncommitted work is dropped, as today.
2. **Cheap gates on the kept diff** (`headBefore..kept`): verify.sh not modified, role guard, review, TDD gate.
   A rejection resets to `headBefore` (as today) and counts as a failed attempt.
3. **Milestone met?** The session claims it (a marker, e.g. a `MILESTONE-MET` file or a line in its reply; builder's
   call) and the loop runs the item's check command itself. Met + passes -> close the milestone (below). Otherwise:
4. **Continue.** If the session kept commits, it made progress: run the existing tool-less handoff, append the summary
   to NOTES.md under the milestone, and start the next session on the same item with it. Progress resets the failure
   count. A session that kept nothing counts as a failed attempt and goes to the existing ladder
   (retry on a stronger rung, then split, then analyze/block). Split now cuts a milestone into 2-4 smaller milestones,
   each still something a user can see or run.

### When a milestone closes

- QA once, on the whole milestone diff (`milestoneStart..HEAD`), with the milestone's check and ACCEPTANCE.md text.
  QA FAIL does not reset: the milestone reopens and the QA finding is the next session's task (lastFail).
- Lead once (replaces "every 8 greens"; tickets, regressions and block streaks still trigger it early). The lead keeps
  judging check strength (that is what catches a 90% threshold or a "non-blank" check) and files `fix:` items.
- Mark done, archive, commit.

### Unchanged

Lineage stall detection (counts sessions per item; a milestone now legitimately takes several, so the threshold is
measured in sessions without progress, builder's call), curate (10k NOTES bytes), references, tickets, the UI, the
consultant, role guard, evidence rules, `goalMet` / DONE handling.

## Measuring it

Fresh project with the h2h GOAL.md and ROMs, qwen4 on the GPU box, the new loop. Compare with qwenchip-8 (v0.1.0) and
the standalone runs: wall time to all milestones green, share of model time in non-increment roles, number of
sessions, and whether the TUI really plays (a person checks, as with Cursor's and Caveling's builds).

## Left to the builder

Exact prompt wording; the milestone-met marker; how many commits back the "keep what is green" search goes; the new
timeout and stall thresholds; whether tighten is dropped or reduced to dedupe; how an existing micro-item PLAN.md is
handled when a project starts on the new loop (simplest: the lead rewrites it into milestone items once).
