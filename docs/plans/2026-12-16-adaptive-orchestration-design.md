# Adaptive orchestration for OpenLoop

**Status — Proposal, 16 December 2026.** This extends the [solo-first fast path](2026-12-16-fast-path-design.md). The scheduling policy and performance targets below still need validation.

## Goal

Let a local model work uninterrupted while it makes progress. Spend additional model time on unresolved requirements, independent verification and diagnosis. A small repair should need little coordination. A multi-day build should retain what it has learned across sessions and goals.

All scheduling, evidence tracking and reporting belong in OpenLoop. The policy must work without project-specific branches, changes to a project's goal, or hand-written fixes in the projects being evaluated.

## What the timing tells us

In QwenBan run F, goal 1 took about 59 minutes. The builder spent 21 minutes on the goal and the other steps took about 38 minutes. Two findings from the same first play had different outcomes.

- **Invalid level.** The tester saw that `--level 0` opened the level list. The lead later reproduced the bug on a real terminal and filed work. The log said “check already passes” **after** a builder had fixed it and added a regression test.
- **Flicker.** The tester saw a full-screen clear on every redraw and recorded it in the notes. No fix entered the plan. OpenLoop declared the goal met with the flicker still present.

| Phase | Observed, rounded | Target for a run with no new defects |
|---|---:|---:|
| Setup | 3.5 min | 2 min |
| Builder | 21 min | 21 min |
| Independent UX test | 5 min | 5 min |
| Release preparation, review and QA | 12.7 min | 4–6 min |
| Additional diagnosis, repair and QA | ~10 min | As needed |
| Playbook curation | 2.5 min | Defer until a builder needs it |
| Final lead review | 2 min | 0–2 min |
| Final gate | 2 min | 2 min |

**34–38 minutes is a target for a clean run.** A run that reveals a defect must pay for its repair and independent retest. The 21-minute solo session measures builder time. A fair end-to-end comparison needs the same starting revision and the same independent acceptance criteria for both arms.

## How the loop chooses the next action

After each session or check, Go code evaluates the current evidence and selects the next action. Use a model when the decision requires judgment, such as resolving contradictory requirements or diagnosing a failure. Record the reason for each selection.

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

**Existing fix in `3acbd7d`.** The normal tester instruction reserved fixes for milestones marked `- [x]`. The fast plan has no such milestone rows after the solo build. The new fast-plan prompt treats every acceptance milestone as closed **for filing purposes**. It tells the tester to file each gap against `GOAL.md`, including conventions, instead of recording it as `later:`. On a normal plan, a genuinely future feature can still wait for its scheduled milestone.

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

## Scale supervision with risk

| Decision | Small repair | New application | Complex, multi-goal project |
|---|---|---|---|
| Initial planning | Reproduce the defect | Define observable outcomes | Identify architectural boundaries and dependencies |
| Builder | One focused session | Solo first | Work toward the next testable milestone |
| Lead | Ambiguity or repeated failure | Coverage gaps | Dependency changes, contradictions or stalled progress |
| QA | Reproduce before and after | Independent feature checks | Targeted checks plus regression coverage |
| UX | Exercise affected workflows | Test first use | Test real workflows at meaningful boundaries |
| Acceptance | Final gate | Final gate | Final gate including earlier goals |

These are starting points. Escalate when evidence reveals risk and return to focused work when the uncertainty is resolved.

## Implementation sequence

The local changes at the time of writing combine overlapping lead reviews, defer curation, share a post-change check within one attempt, request missing milestone checks and remember which release-tag setup passed. They provide a starting point for the broader policy.

1. **Evidence tracking.** Extend check history with goal identity, dependencies, freshness and verification source. Test changed commands, ignored inputs, restarts and reused milestone names.
2. **Scheduling.** Implement a deterministic decision function that returns one action and its reason. First log what it would choose alongside the current loop without changing execution.
3. **Failure classification.** Distinguish product defects, weak checks, contradictory requirements, infrastructure failures and session limits. Test that each leads to a bounded recovery path.
4. **Context continuity.** Preserve productive builder context or create a compact handoff when the session is near its limit. Keep independent review contexts fresh.
5. **Telemetry and rollout.** Measure time and tokens per role, repeated commands, retries, defects discovered, reopened work and wall time per independently accepted goal. Enable the policy per run until the comparison is convincing.

## How to evaluate it

Compare plain OpenCode, the existing OpenLoop policy and adaptive scheduling on a small repair, a new build and a later goal with substantial regression history. Hold the starting revision, goal, model, quantization, hardware, reasoning settings and output allowance fixed. Run competing trials serially on the same GPU. Preserve all attempts and use the same external evaluator for every result.

Report time to first working result and time to independent acceptance separately. Count missed requirements, regressions and user-visible defects alongside time saved. Track confirmed findings that never received a work item or a ruling.

Replay both run F failures as regression cases. For the boundary bug, verify that a misleading pass outside a terminal cannot hide the real behavior. For flicker, supply a tester report with a confirmed goal violation, no filed fix and green automated checks. The scheduler must keep the play unresolved, queue exactly one fix even after a restart, and require a successful independent recheck before accepting the repair.

Adopt the policy when repeated trials reduce wall time per clean pass while preserving the acceptance bar. Keep an explicit breakdown of where time moved and which checks caught defects.
