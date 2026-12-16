# Adaptive orchestration for OpenLoop

**Partially implemented as of `77a23f4`, 16 December 2026.** OpenLoop already makes several scheduling decisions in Go. The [solo-first fast path](2026-12-16-fast-path-design.md) remains opt-in with `OPENLOOP_FAST=on`. The [incident review](#incident-review-and-recommended-priorities) proposes targeted changes first. The general scheduler is deferred. Run G used `ac91267` and preceded the tester prompt change in `77a23f4`.

## What works today

| Area | Implemented | Remaining gap |
|---|---|---|
| Scheduling | [`nextWork`](../../review.go) combines overlapping lead reviews. The [worker](../../main.go) defers curation until a builder item and shares one post-change check between TDD and item closure. | The loop still follows plan order and fixed triggers. It lacks a single policy that selects and explains the next action from evidence. |
| Milestone coverage | [`missingProofs`](../../main.go) identifies milestones without current-goal check names. [QA](../../review.go) checks the coverage item again before closure. | A tagged command can still test the wrong behavior. |
| UX findings | [`rolePrompt`](../../roles.go) tells the fast-path tester to file goal violations. The worker handles fixes that actually enter the plan. | A finding recorded only in notes can still escape verification. There is no durable link from each finding to its fix and recheck. |
| Release prep | The solo prompt asks the builder to maintain the guides. Release prep requests a fresh-clone proof. Fast mode skips separate QA on release prep and UX plays. Ordinary fixes still go through QA by default. | The [release check](../../main.go) checks file presence and guide freshness. It cannot verify that the documented steps work. |
| Acceptance | [Check history](../../checkruns.go) records attempts. [`gateCheck`](../../oracle.go) tries the last successful tag setup first for the same check name and command. | The existing source cache fingerprints tracked files. Changes to ignored fixtures can leave stale passes. |
| Recovery and cost | The worker keeps green commits, supports [handoffs](../../main.go) after some aborts and [escalates stalled work](../../lineage.go). [Telemetry](../../telemetry.go) records role, time, tool calls and tokens. | The loop cannot yet attribute each defect to a discovering role and follow it through independent confirmation. |

The scheduling and check-reuse changes landed in `4de579a`. [The regression tests](../../loop_efficiency_test.go) exercise the scheduler with a stand-in for OpenCode, coverage across goals and tag ordering. They establish control flow. Live model speed and final product quality require separate measurements.

## Goal

Let a local model work uninterrupted while it makes progress. Spend additional model time on unresolved requirements, independent verification and diagnosis. A small repair should need little coordination. A multi-day build should retain what it has learned across sessions and goals.

All scheduling, evidence tracking and reporting belong in OpenLoop. The policy must work without project-specific branches, changes to a project's goal, or hand-written fixes in the projects being evaluated.

## What the timing tells us

In QwenBan run F, goal 1 took about 59 minutes. The builder spent 21 minutes on the goal and the other steps took about 38 minutes. Two findings from the same first play had different outcomes.

- **Invalid level.** The tester saw that `--level 0` opened the level list. The lead later reproduced the bug on a real terminal and filed work. The log said “check already passes” **after** a builder had fixed it and added a regression test.
- **Flicker.** The tester saw a full-screen clear on every redraw and recorded it in the notes. No fix entered the plan. OpenLoop declared the goal met with the flicker still present.

### Run G with the partial implementation

Goal 1 reached OpenLoop’s completion gate **19m21s sooner (33%)** in run G. The builder accounted for 4m29s of the difference. Time outside the solo session fell by 14m52s, including time spent on a real repair in F.

| Goal 1 phase | Run F · `8d8c1ee` | Run G · `ac91267` |
|---|---:|---:|
| Branch start through bootstrap | 3m10s | 2m36s |
| Solo builder | 20m52s | 16m23s |
| First play | 4m45s | 8m17s |
| Release prep through closure | 12m39s | 7m43s |
| Release closure to gate start | 14m44s | 1m46s |
| Final gate | 2m11s | 2m14s |
| **Total outside solo** | **37m49s** | **22m57s** |
| **Total to goal met** | **58m41s** | **39m20s** |

Times come from the QwenBan worker journal on 16 December 2026, from the branch log line to the goal-met line (UTC 14:36:55–15:35:36 and 17:43:13–18:22:33). The solo row uses reported session duration. Totals include short transitions between phases. F included release QA, two lead reviews, the boundary repair and its QA, and curation. G included release review without separate QA, one lead review and no repair or curation. Several things changed together, so the comparison cannot isolate the effect of any single change.

**What the play established.** The tester recorded zero `ESC[2J` clears in the list and level during G’s first play (QwenBan commit `4f06a0c`). The tester could not exercise resize through the play tool. A separate M6 check used a real terminal resize and checked the resulting display. These are automated observations. The independent end-of-run UX score was still pending at this checkpoint.

**What still failed.** The tester again cited the absence of checked-off plan items when filing no fixes. The report listed minor observations and untested behavior. It did not establish a missed goal violation this time. G therefore leaves the finding-to-fix safeguard unproven. Test it with a known defect and verify that the loop files exactly one fix and rechecks it.

**Goal 2 checkpoint.** The second solo started at 18:25:24 UTC and compacted from 145.0k to 37.7k tokens at 18:44:12. This is a useful case for testing a handoff near the context limit. Compaction alone does not establish that work was lost.

**34–38 minutes remains the clean-run target.** G finished 1m20s above the upper bound. A run that reveals a defect must pay for its repair and independent retest. Compare complete runs from the same starting revision under the same independent acceptance criteria.

## Proposed scheduling policy (deferred)

After each session or check, the scheduler should evaluate current evidence, select one action and record why. Use a model when the decision requires judgment, such as resolving contradictory requirements or diagnosing a failure. The following diagram and table describe the target behavior.

```mermaid
flowchart TD
    A[Read goal and existing evidence] --> B[Choose the next action]
    B -->|Unfinished work| C[Build or continue a milestone]
    C --> D[Run affected checks]
    D --> B
    B -->|Repeated failure or contradiction| E[Investigate and replan]
    E --> B
    B -->|Missing independent evidence| F[Targeted QA or blind UX test]
    F -->|Finding| K[Match finding to planned work]
    K -->|Confirmed gap| L[Queue or reuse a fix]
    K -->|Unclear or disputed| E
    L --> C
    D -->|Fix passes its check| M[Independently repeat affected workflow]
    M -->|Still broken| K
    M -->|Confirmed fixed| B
    F -->|Verified| B
    B -->|Release work remains| G[Prepare and verify release]
    G --> B
    B -->|Ready for acceptance| H[Final gate including earlier goals]
    H -->|Failure| I[Record failing checks]
    I --> B
    H -->|Pass| J[DONE]
```

| Signal | Next action |
|---|---|
| An urgent ticket or regression arrives | Reassess affected work before starting another item. |
| The builder completes seven of ten milestones | Keep verified results and work on the next unmet dependency. |
| A session reaches its limit with green commits | Resume from the last verified state with a short handoff. |
| A check passes before work begins | Inspect what it proves. A reported defect with a passing check needs a better reproduction. |
| A command fails because a service is unavailable | Back off and retry the service without charging the builder a failed attempt. |
| The same failure recurs twice without progress | Investigate the cause, check the test itself and choose a different approach. |
| Several fixes revisit one subsystem | Ask the lead to review the design and consolidate related work. |
| The evidence covers functionality but misses a real user workflow | Run a fresh tester against the actual interface. |
| The tester reports a goal violation without filing work | Keep the finding open. Link it to existing work or queue a fix and an independent recheck. |
| Documentation matches current behavior | Reuse current examples and verify installation, build and startup in a fresh clone. |
| No work remains and required evidence is current | Run the final gate once. Reopen specific failures. |
| No action can advance the goal | Report the blocker and preserve evidence. Bound retries to prevent idle review cycles. |

### From a tester finding to a verified fix

**Prompt history.** The normal tester instruction reserves fixes for milestones marked `- [x]`. The fast plan has no such milestone rows after the solo build. Commit `3acbd7d` added a fast-path instruction treating every acceptance milestone as closed for filing purposes, but left the conflicting normal rule in the same prompt. Commit `77a23f4` in [roles.go](../../roles.go) replaces that rule on the fast path. [TestFastPlayFilesFixes](../../main_test.go) checks the prompt text. A behavioral test still needs to show that a reported gap produces work.

**Proposed safeguard in OpenLoop.** The prompt tells the tester what to do. The scheduler should also verify that each reported gap has a next step.

1. Have the tester return a structured finding with the requirement, tested revision, reproduction steps, expected behavior, observation and evidence. Require an explicit verdict for each workflow it tested.
2. Before marking the play verified, match each confirmed gap to an open item. Reuse an existing fix or create one. If the report and verdict disagree, request a focused ruling using the saved evidence. An empty plan alone cannot establish a clean play.
3. Keep the finding open through repair. After the fix passes its check, have a fresh tester repeat the affected workflow on the candidate. Close the finding on a verified fix or an evidence-backed ruling that it falls outside the goal. Unresolved goal violations block `DONE`.

For flicker, the recheck needs evidence across redraws. Record terminal output during several moves and distinguish the initial screen clear from repeated clears during play. A single screenshot can look correct in both cases.

## Evidence that survives a session

Maintain a per-goal record under OpenLoop's existing Git-local state. For each requirement, retain its goal revision, milestone, check name and command, tested source revision, relevant input fingerprints, result, duration, output or artifact reference, and who verified it.

For example, a **hypothetical** point in a Qwen8080-style goal could look like this.

| Requirement | State | Evidence or next action |
|---|---|---|
| Earlier CPU compatibility | Verified | Independent regression suite |
| Disk access | Verified | File round-trip checks |
| Interactive interpreter | Verified | Real terminal session |
| Compiled program produces expected output | Failed | Reproduce the output mismatch and isolate its cause |
| Release installation | Pending | Test the documented installation on the final candidate |

The next builder gets the failing command, expected and actual output, relevant interfaces, prior attempts and the nearest green revision. Keep the tester blind to the builder's conclusions until it has exercised the product.

### When evidence can be reused

- A milestone tag identifies coverage. A passing command establishes only the behavior it actually tested.
- Bind results to the goal, check definition and inputs. A later goal may reuse the same milestone number.
- Invalidate affected evidence when source, fixtures, configuration, dependencies or relevant runtime conditions change. If an input cannot be fingerprinted reliably, rerun the affected check. A clean Git tree alone cannot account for ignored fixtures.
- Keep failed attempts alongside retries. A pass with a temporary local release tag should say so explicitly.
- Track automated checks, independent UX sessions and human confirmation separately. A rendered screen alone cannot establish playability.
- Preserve the final gate, earlier goals' regression coverage, open-ticket checks and release requirements. Never let a model's completion claim bypass them.

## Supervision examples (illustrative only)

| Decision | Small repair | New application | Complex, multi-goal project |
|---|---|---|---|
| Initial planning | Reproduce the defect | Define observable outcomes | Identify architectural boundaries and dependencies |
| Builder | One focused session | Solo first | Work toward the next testable milestone |
| Lead | Ambiguity or repeated failure | Coverage gaps | Dependency changes, contradictions or stalled progress |
| QA | Reproduce before and after | Independent feature checks | Targeted checks plus regression coverage |
| UX | Exercise affected workflows | Test first use | Test real workflows at meaningful boundaries |
| Acceptance | Final gate | Final gate | Final gate including earlier goals |

These examples describe different workloads. Keep one loop and avoid adding three configuration modes.

## Incident review and recommended priorities

**16 December 2026 · Review of runs E–G and the Qwen8080 ticket workflow.** The most actionable failures occurred inside an existing step. The lead repeated checks, a tester recorded a defect without filing work, and a session interrupted the controller. Address those failure paths before replacing the scheduler. The finding safeguard above remains necessary even if scheduling stays unchanged.

### Trust boundaries

The controller owns the active goal, its own state and the host services. Each session should receive write access only to the project files and scratch space its role needs. A tester can submit findings and evidence. A reviewer can submit a verdict. Neither should be able to change the product it judges.

- **Existing protections.** The [increment path](../../main.go) rejects a changed `GOAL.md` or `verify.sh` after the session. [Role checks](../../roles.go) constrain selected writes. After the run G interruption, `ac91267` added [command restrictions](../../agent.go) and [a signal guard](../../sigguard.go) for the loop and benchmark runner. The guard ignores `SIGTERM` when systemd reports the unit active or reloading; a stray `SIGTERM` to both units was ignored in a live test on 16 December. That a normal `systemctl stop` still ends them is expected (systemd marks the unit deactivating first) but not yet observed.
- **Remaining exposure.** Since `d2f3111` the solo path puts back a changed `GOAL.md` or `verify.sh` and keeps the rest of its work; it still has no role policy for other files. Sessions still share the controller's OS user. A post-session diff cannot undo host changes, and a process cannot catch `SIGKILL`. A classifier cannot recover a controller that is no longer running.
- **Proposed enforcement.** Apply one Go role policy before accepting changes from any session, including solo and recovery. Protect the actual goal file regardless of spelling. Keep initial goal creation and authorized goal replacement separate from ordinary sessions. Run sessions under a dedicated unprivileged user in an isolated workspace. Keep controller files, credentials, service controls and other projects outside its authority. Let the controller validate and import only allowed changes.
- **Acceptance test.** In an isolated fixture, verify that an out-of-role write is rejected, the original goal survives, the worker cannot interrupt the test controller, and an operator can still stop the service normally.

### 1. Classify failures in the existing loop

Add a small Go function that takes observed facts and returns a failure class, one recovery action and a reason. Reuse existing retry limits and persist the last action across restarts. On exhausted recovery, retain the evidence and escalate once or report a blocker. Do not retry an identical action indefinitely.

| Incident or signal | Class | First bounded response |
|---|---|---|
| A non-terminal check passes while the reported terminal workflow fails, as with `--level 0` | Weak check | Reproduce once in the reported environment and require the expected output and exit status. Preserve both observations if they disagree. |
| A ruling conflicts with a goal line a session rewrote, as with T4 (Qwen8080 commit `4f9c52f`, 15 December) | Goal integrity or contradictory requirement | Compare against the authorized goal revision first. Reject an unauthorized change. Send a genuine conflict to the lead for one evidence-backed ruling. |
| A session interrupts the loop or benchmark runner | Infrastructure interruption | On recovery, inspect the run marker and exit evidence before resuming verified work. Preserve operator stops and avoid charging a product retry. |
| A solo reaches its time limit, as in run E at 45 minutes | Session limit | Verify retained work, preserve a handoff when possible and continue only the unfinished portion. The existing fast path already retains verified progress after a cutoff. |
| A reliable check reproduces incorrect behavior | Product defect | Queue one targeted fix and an independent recheck. |
| Evidence cannot distinguish the cause | Unknown | Gather one focused diagnostic and retain an unresolved result if still ambiguous. |

A passing check alone cannot reveal an untested workflow. The classifier needs the conflicting observation. Replay the incident fixtures before claiming how many failures it would have prevented.

For a routine bug ticket, use **reproduce → fix → one independent tester recheck**. Skip intermediate lead rounds while the evidence is consistent and progress continues. Escalate a disputed premise, a new urgent dependency or a stalled repair. Keep ordinary fix review, QA and final acceptance.

### 2. Preserve solo context near the limit

The review reports that both goal 2 solo sessions compacted near 145k tokens. Trial one short checkpoint around 80% of a known model context window. Treat that threshold as a hypothesis. The current [handoff](../../main.go) resumes some stopped increments for a short summary. Its prompt assumes the session has already stopped, so adapt the wording for an active solo.

Save the last verified revision, commands and results, ruled-out approaches and the next step. Avoid interrupting a productive session solely to summarize it. If the context window is unknown, disable the percentage trigger. Reserve time separately for a handoff before the wall-clock deadline. Test a context-heavy run and a time-limited run independently.

### 3. Add two outcome metrics

| Metric | Definition |
|---|---|
| Wall time per independently accepted goal | Total elapsed time for the matched trial group, including failed attempts and retries, divided by independently accepted goals. With zero acceptances, report elapsed time and zero successes. |
| Confirmed findings without a work item | Count distinct confirmed, in-scope findings with no linked work item at the end of a goal or when a run stops. Deduplicate across restarts. Keep evidence for any ruling that removes a finding from scope. |

The second metric needs durable finding records. Until those exist, report coverage as unknown when reports cannot be reconciled. Use existing session logs for token and tool-call investigations.

### Deferred work

- Revisit a general decision function and a parallel log-only trial when repeated incidents show the current loop picking the wrong next action despite reliable evidence.
- Keep the fast path and the ticket rule above. Reconsider additional supervision modes only if those rules fail on recurring workloads.
- Defer broad fingerprinting of fixtures and runtime conditions. When input freshness is uncertain, rerun the affected check. The current tracked-tree cache still needs a way to bypass reuse in that case.

## How to evaluate it

Compare plain OpenCode, the existing OpenLoop policy and one proposed change at a time on a small repair, a new build and a later goal with substantial regression history. Hold the starting revision, goal, model, quantization, hardware, reasoning settings and output allowance fixed. Run competing trials serially on the same GPU. Preserve all attempts and use the same external evaluator for every result.

Report the two outcome metrics above. Keep the same acceptance tests for missed requirements, regressions and user-visible defects in every trial. A faster build with an unresolved goal violation fails acceptance.

**Implemented benchmark coverage (`6b09922`).** The [QwenBan UX scorer](../../bench_ux.go) checks invalid level handling in a terminal, unknown flags, repeated full-screen clears and keys after Escape. [Its test](../../bench_ux_test.go) exercises a clean fixture and one with both run F defects. The [benchmark runner](../../bench_cmd.go) scores the result after the run. This score cannot reopen work inside the loop.

**Missing finding-tracking regression.** Supply a tester report with a confirmed goal violation, no filed fix and green automated checks. The loop must keep the play unresolved, queue exactly one fix even after a restart, and require a successful independent recheck before accepting the repair.

Adopt each change when repeated trials reduce wall time per clean pass while preserving the acceptance bar. Keep an explicit breakdown of where time moved and which checks caught defects.
