# Refine + Bug-Hunt Modes Implementation Plan

> **For Claude:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** When PLAN.md is exhausted, the driver spawns a refinement session (rewrite PLAN.md toward "fully playable"), then a bug-hunt session, stopping when the goal is met or N rounds (default 10) elapse.

**Architecture:** Extend main.go: detect empty plan → spawn refinement session → re-check plan → if still empty, spawn bug-hunt session → count rounds → stop at goal met or cap.

**Tech Stack:** Go stdlib only.

---

### Task 1: Empty-plan detection + round counting

**Files:**
- Modify: `main.go`
- Test: `main_test.go`

**Step 1: Write failing test**

```go
func TestEmptyPlanDetection(t *testing.T) {
    // write temp PLAN.md with no unchecked items
    // nextIncrement returns ""
}
```

**Step 2: Run test to verify it fails**

Run: `go test ./...`
Expected: FAIL

**Step 3: Implement**

Add `rounds` counter and `maxRounds` const (10). In main loop: if nextIncrement returns empty, spawn refinement session (prompt: "PLAN is done. Goal: all hardware test ROMs pass AND desktop renders a real game. Rewrite PLAN.md with the remaining increments needed to reach that goal, then stop."). Re-check plan. If still empty, spawn bug-hunt session (prompt: "Run cargo test --workspace and the hardware test ROMs. Fix failures, commit, mark done."). Increment rounds; if rounds >= maxRounds, print "stopping after N rounds" and exit.

**Step 4: Run tests**

Run: `go test ./...`
Expected: PASS

**Step 5: Commit**

```bash
git add main.go main_test.go
git commit -m "feat: refine+hunt modes when plan exhausted"
```
