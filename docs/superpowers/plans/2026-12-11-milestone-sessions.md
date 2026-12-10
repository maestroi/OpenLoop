# Milestone Sessions Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Plan items become user-visible milestones that a session works on until met or out of budget, keeping green commits and continuing in the next session; QA and the lead run once per closed milestone.

**Architecture:** New `milestone.go` holds the pure helpers (check parsing, keep-newest-green, check runner, claim marker). `main.go`'s increment loop uses them: a session end keeps what is green, runs the cheap gates on the kept diff, and either closes the item (QA + lead) or continues it. Prompts drop the "~10 minutes, one file" sizing.

**Tech Stack:** Go (single `main` package, stdlib only), git, opencode sessions. Tests: `go test ./...`.

**Spec:** `docs/superpowers/specs/2026-12-11-milestone-sessions-design.md`

## Global Constraints

- Baseline is tag `v0.1.0`; nothing changes for models, role guard, references, tickets, UI, consultant, deploy.
- Context cap stays 90k (`main.go` runSession); `incrementTimeout` becomes `60 * time.Minute`.
- A milestone item looks like `M5 Br8kout plays in the TUI (check: <command>)`; an item without `(check: ...)` (a `fix:` item, or a legacy plan) behaves as in v0.1.0: it closes when its session is green and passes the gates.
- The check command comes from the item line read **before** the session (`line`), never re-read from PLAN.md after it: the session can edit PLAN.md.
- Committed green progress is never discarded by a later failure in the same session; only a gate rejection (review/TDD/role guard/verify.sh edited) resets to `headBefore`.
- No prompt may contain the v0.1.0 sizing rule ("one file or one failing test", "about 10 minutes", "~10 minutes").

## Review Focus

- Session ends with uncommitted but green work: it must be committed (`openloop: wip ...`) and kept, not dropped (test in Task 1).
- Session's last commit is red on top of earlier green commits: keep the newest green one (Task 1).
- Check command that never exits (a TUI started by mistake): `runCheck` must time out and kill the process group (Task 1).
- Session weakens its own check by editing the PLAN.md line: the loop still runs the original command (Task 3).
- Loop restarted mid-milestone: QA diffs from the first session after the restart; accepted, marked `ponytail:` (Task 3).

---

### Task 1: Milestone helpers

**Files:**
- Create: `milestone.go`
- Test: `milestone_test.go`

**Interfaces:**
- Consumes: `verify(repo) (string, error)`, `gitReset(repo, head)`, `gitHead(repo)`, `gitDirty(repo)`, `gitCommit(repo, msg)`, `killGroup(cmd)`, `readVerdict(path) string`, `verifyTimeout` (all existing).
- Produces:
  - `milestoneCheck(line string) string` — the command inside the last `(check: ...)` of the line, trimmed, backticks stripped; `""` if none.
  - `keepGreen(repo, headBefore, line string, maxBack int) string` — commits a dirty tree as `openloop: wip <first line of line>`; then walks HEAD, HEAD~1, … (at most `maxBack` commits, never past `headBefore`) and resets to the first whose `verify` passes; if none, resets to `headBefore`. Returns the kept commit hash.
  - `runCheck(repo, cmd string) (string, error)` — `sh -c cmd` in repo, `verifyTimeout`, `killGroup`, combined output.
  - `milestoneClaimed(repo string) string` — `readVerdict(repo+"/MILESTONE-MET")`: the session's claim text, or `""`.

- [ ] **Step 1: Write the failing tests** in `milestone_test.go` (temp git repos like `TestBlockedSkippedAndResetRestores`; `verify.sh` content controls green/red):

```go
func TestMilestoneCheck(t *testing.T) {
	for line, want := range map[string]string{
		"M5 Br8kout plays (check: `sh scripts/evidence.sh`)":        "sh scripts/evidence.sh",
		"M3 IBM (check: a) then (check: ./verify.sh && echo ok)":    "./verify.sh && echo ok",
		"fix: corax 8XY6 sets VF":                                   "",
	} {
		if got := milestoneCheck(line); got != want {
			t.Errorf("milestoneCheck(%q) = %q, want %q", line, got, want)
		}
	}
}

// commits: base (green) -> g1 (green) -> r1 (red); keepGreen keeps g1
func TestKeepGreenDropsRedTip(t *testing.T)            // kept == hash of g1, HEAD == g1
// base -> g1, plus an uncommitted green change: committed as "openloop: wip M1 x" and kept
func TestKeepGreenCommitsGreenWorkingTree(t *testing.T) // kept == HEAD, log subject starts with "openloop: wip"
// base -> r1 -> r2, maxBack 5: nothing green after base
func TestKeepGreenFallsBackToHeadBefore(t *testing.T)   // kept == base, HEAD == base, tree clean
// maxBack 1 with base -> g1 -> r1 -> r2: stops after one step back, returns base
func TestKeepGreenRespectsMaxBack(t *testing.T)

func TestRunCheckTimesOut(t *testing.T) // set a package var checkTimeout = 2*time.Second in the test; cmd "sleep 60" returns error within 15s
func TestMilestoneClaimed(t *testing.T) // file "MILESTONE-MET" with "met: x" -> "met: x", file removed; absent -> ""
```

Make the commit body of each test explicit; "green" commits contain `verify.sh` = `exit 0`, "red" = `exit 1`.

- [ ] **Step 2: Run to verify they fail**

Run: `go test -run 'Milestone|KeepGreen|RunCheck' ./...`
Expected: FAIL, undefined: milestoneCheck, keepGreen, runCheck, milestoneClaimed.

- [ ] **Step 3: Implement the four functions in `milestone.go`**

`runCheck` uses a package var `checkTimeout = verifyTimeout` (var so the test can shorten it). `keepGreen` walks with `git rev-parse HEAD~k` and `gitReset`; it checks `git merge-base --is-ancestor headBefore <c>` and stops at `headBefore`.

- [ ] **Step 4: Run to verify they pass**

Run: `go test ./...`
Expected: PASS (all old tests too).

- [ ] **Step 5: Commit**

```bash
git add milestone.go milestone_test.go
git commit -m "milestone: check parsing, keep-newest-green, check runner, claim marker"
```

### Task 2: Prompts without micro-sizing

**Files:**
- Modify: `main.go:86` (tighten), `main.go:118` (refine), `main.go:160` (increment prompt), `main.go:213` (split), `main.go:432` (PLAN bootstrap), `main.go:25` (`incrementTimeout`)
- Modify: `review.go:548` (lead prompt)
- Test: `main_test.go`

**Interfaces:**
- Produces: `const milestoneRule string` in `milestone.go` — the shared sizing sentence, used by bootstrap, refine, split and lead: "Each `- [ ]` item is one milestone a user can see or run (from ACCEPTANCE.md, e.g. `M5 Br8kout plays in the TUI (check: <command>)`), naming the command that proves it; a session works on it until the check passes and it may take several sessions. Small `- [ ] fix: ...` items are only for one failing or weak check after a milestone closed."
- Produces: `const milestoneSessionNote string` — appended to the increment prompt: "Work toward this item until its check passes. After every step that leaves ./verify.sh green, commit it. When the check passes, write a file MILESTONE-MET with the command and its real output (2-6 lines). If you run low on room, stop at a green commit and say in 3-5 lines what is done and what is next."

- [ ] **Step 1: Write the failing test**

```go
func TestNoMicroSizingInPrompts(t *testing.T) {
	for _, f := range []string{"main.go", "review.go", "lineage.go", "oracle.go", "roles.go"} {
		b, _ := os.ReadFile(f)
		for _, bad := range []string{"one file or one failing test", "about 10 minutes", "~10 minutes"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s still contains %q", f, bad)
			}
		}
	}
	if !strings.Contains(milestoneRule, "(check:") || !strings.Contains(milestoneSessionNote, "MILESTONE-MET") {
		t.Fatal("rule constants missing their key parts")
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `go test -run TestNoMicroSizingInPrompts ./...`
Expected: FAIL listing main.go matches.

- [ ] **Step 3: Rewrite the prompts**

- PLAN bootstrap: keep walking skeleton -> MVP -> correctness -> polish order and the `[devops]`/`[ux]` items; replace the sizing sentence with `milestoneRule`; one item per ACCEPTANCE.md milestone; a milestone whose only check is a person uses the headless proxy and is followed by the `[ux]` item.
- Tighten: drop splitting; keep only "merge duplicates; a test that fails until a later fix merges with that fix".
- Refine step 2: "each unmet milestone becomes one item per `milestoneRule`".
- Split: "replace it with 2-4 smaller milestones, each still something a user can see or run, each with its own `(check: ...)`"; keep the prerequisite and NOTES/PLAN-only rules.
- Lead: add `milestoneRule`; its per-check additions are `fix:` items.
- Increment prompt: append `milestoneSessionNote`; replace "Commit if green, mark it done in PLAN.md" with "Commit each green step; do not mark it done, the loop does".
- `incrementTimeout = 60 * time.Minute` and update `TestTimeoutFor` if it pins 20 min.

- [ ] **Step 4: Run to verify it passes**

Run: `go test ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add main.go review.go milestone.go main_test.go
git commit -m "prompts: plan items are milestones; sessions commit each green step; increment timeout 60 min"
```

### Task 3: Loop: keep, continue, close

**Files:**
- Modify: `main.go:157-250` (the increment branch of the loop)
- Modify: `lineage.go` call site only (tick on no-progress sessions)
- Test: `milestone_test.go`

**Interfaces:**
- Consumes: Task 1 functions; existing `review`, `tdd`, `roleGuard`, `qa`, `handoff`, `decide`, `lineageTick`, `markDone`, `appendNote`.
- Produces: `func sessionOutcome(kept, headBefore, check, claim string, checkErr error) outcome` in `milestone.go` with `type outcome int` and consts `closeItem`, `continueItem`, `failItem` — the pure decision:
  - `kept == headBefore` -> `failItem`
  - `check == ""` -> `closeItem` (fix item / legacy plan: green + gates = done)
  - `claim != "" && checkErr == nil` -> `closeItem`
  - otherwise -> `continueItem`

- [ ] **Step 1: Write the failing test**

```go
func TestSessionOutcome(t *testing.T) {
	ok, bad := error(nil), errors.New("exit 1")
	cases := []struct {
		kept, check, claim string
		err                error
		want               outcome
	}{
		{"base", "sh e.sh", "met", ok, failItem},      // nothing kept
		{"c1", "", "", ok, closeItem},                 // fix item, green
		{"c1", "sh e.sh", "met", ok, closeItem},       // claimed and the loop's run passes
		{"c1", "sh e.sh", "met", bad, continueItem},   // claimed, but the loop's run fails
		{"c1", "sh e.sh", "", ok, continueItem},       // progress, no claim
	}
	for _, c := range cases {
		if got := sessionOutcome(c.kept, "base", c.check, c.claim, c.err); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `go test -run TestSessionOutcome ./...`
Expected: FAIL, undefined: sessionOutcome.

- [ ] **Step 3: Implement `sessionOutcome` and rewire the loop**

New flow after `runSession` returns (either way), replacing the gate chain and the reset-on-any-failure:

1. Infra failure (quick fail / `provider.` error): reset and `pause`, as today.
2. `check := milestoneCheck(line)` (from the pre-session `line`); `claim := milestoneClaimed(repo)`.
3. If the session was aborted (`selfAbort`), run `handoff` before anything else (it needs the live session).
4. `kept := keepGreen(repo, headBefore, line, 5)`.
5. If `kept != headBefore`: the cheap gates on `headBefore..kept` in today's order (verify.sh modified, `roleGuard`, `review`, `tdd`). A rejection -> `gitReset(repo, headBefore)`, `kept = headBefore`, and the rejection is `reason`.
6. If `check != ""` and `claim != ""`: `_, checkErr = runCheck(repo, check)`.
7. `switch sessionOutcome(...)`:
   - `failItem`: today's failure branch unchanged (attempts++, note, lastFail, `decide` -> retry/split/block), with `tooBig` set when the session was aborted or timed out. `lineageTick` only here.
   - `continueItem`: `attempts[line] = 0`; append `- [continue] <line>: <handoff findings or tail of lastSessionText, 600 bytes>` to NOTES.md; set `lastFail` to "Previous session on this item kept its commits; continue from: <same text>" (plus the check output when the claim failed).
   - `closeItem`: `qa(repo, milestoneStart[line], line, log)`; QA FAIL -> treat as `continueItem` with the QA text as lastFail, no reset. QA pass -> `markDone`, commit `openloop: <line>`, `greens = triageEvery` (the lead runs next loop turn), clear `milestoneStart[line]`.
8. `milestoneStart map[string]string`: set to `headBefore` the first time a line is worked on in this process. Mark it `// ponytail: in memory; a restart mid-milestone makes QA see only the diff since the restart. Persist in .git/openloop-milestone if that matters.`
9. Remove `greens++` per session and the per-green `qa` call from the gate chain.

- [ ] **Step 4: Add the PLAN-edit guard test**

```go
// The session rewrites its item's check in PLAN.md; the loop must keep using the original command.
func TestCheckComesFromPreSessionLine(t *testing.T) {
	line := "M5 x (check: sh strict.sh)"
	// simulate: PLAN.md now says (check: true); the loop's value is still milestoneCheck(line)
	if milestoneCheck(line) != "sh strict.sh" { t.Fatal() }
}
```

and in the loop code, assert by construction: `check` is computed from `line` before `runSession`.

- [ ] **Step 5: Run to verify it passes**

Run: `go test ./... && go vet ./...`
Expected: PASS, no vet findings.

- [ ] **Step 6: Commit**

```bash
git add main.go milestone.go milestone_test.go lineage.go
git commit -m "loop: keep green commits, continue a milestone across sessions, QA and lead once per closed milestone"
```

### Task 4: Measure on a fresh project

**Files:** none in the repo (VM work, logged in HANDOFF.md, which stays untracked).

- [ ] **Step 1:** Ask the user before deploying and before starting a loop (memory: ask before restarts). Deploy with the `deploy-openloop` skill.
- [ ] **Step 2:** Create `~/openloop-projects/qwenchip-8m` on the VM with only GOAL.md and `roms/` copied from qwenchip-8's first two commits (`c86efc1`, `f73b95c`), its own deploy key/env like the other projects, qwen4 ladder.
- [ ] **Step 3:** Start it; after it ends or at 3 h, record: wall time to all milestones green, model minutes per role (same awk as in the 2026-12-11 analysis), sessions per milestone, and a person playing Br8kout and Danm8ku in the TUI. Compare with qwenchip-8 (v0.1.0): 7 h, 63 increments, ~45% overhead.
