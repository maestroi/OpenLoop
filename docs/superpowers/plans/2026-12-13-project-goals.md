# Projects with goals, related projects, cross-project tickets: Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A project keeps a history of finished goals in `goals/NN-<slug>/`, starts its next goal in one action, tags a release when a goal's PR is merged, uses other projects' released binaries as tools, and files bug tickets on them.

**Architecture:** All loop-side logic goes in two new Go files in package `main`: `goals.go` (goal folders, next goal, release tag) and `uses.go` (tools from used projects, upstream tickets). `main.go` calls them at fixed points; `control.go` exposes next-goal to the web UI. Everything reuses existing helpers: `gitCommit`, `queueInbox`, `planWithArchive`, `prSummary`, `ghSlug`, `selfExe`.

**Tech Stack:** Go (stdlib only, as today), git and gh CLIs via `os/exec`, Vue 3 dashboard in `web/` (last task only).

**Spec:** `docs/superpowers/specs/2026-12-13-project-goals-design.md`

## Global Constraints

- Go stdlib only; no new dependencies. `gofmt -l .` prints nothing; `go vet ./...` and `go test ./...` pass after every task.
- Every git call the loop makes on a project repo that can run hooks (commit, push, checkout, clone) passes `-c core.hooksPath=/dev/null` (a session may plant hooks).
- Never edit another project's repo except by `queueInbox` into its `.git/openloop-inbox`.
- Tests never touch the real `$HOME` (TestMain already points HOME at a temp dir) or the network; stub `gh` by putting a fake `gh` script first on `PATH` (`t.Setenv("PATH", dir+":"+os.Getenv("PATH"))`).
- Commit messages end with `Co-Authored-By: <your model> <noreply@anthropic.com>`.
- Root files are the current goal; `goals/` is history only.

## Review Focus

1. **next-goal while the loop runs or the tree is dirty**: must refuse with an error and change nothing (Task 2 test `TestNextGoalRefusesDirty`).
2. **A goal slug from user text** (`../x`, spaces, unicode): the folder name must stay inside `goals/` (Task 1 test `TestGoalSlug`).
3. **UPSTREAM.md naming a project not in OPENLOOP_USES, or an unknown project**: not filed, line left as is, one log line (Task 5 test `TestFileUpstreamUnknownProject`).
4. **A used project with no release yet**: no tool, TOOLS.md says "no release yet", the loop continues (Task 4 test `TestRefreshToolsNoRelease`).
5. **The last run's PR not merged at next-goal**: branch from the last run's branch, not the default branch, and say so (Task 2 test `TestNextGoalUnmergedBranchesFromRun`).

---

### Task 1: Goal folders and the gate reading them

**Files:**
- Create: `goals.go`, `goals_test.go`
- Modify: `main.go` (`acceptanceChecks`, the increment prompt string at the `prompt := fmt.Sprintf("Read PLAN.md in %s ...` line)

**Interfaces:**
- Produces: `goalSlug(s string) string`; `goalDirs(repo string) []string` (sorted `goals/NN-*` dirs, absolute); `nextGoalNumber(repo string) int`; `const goalsNote string`.

- [ ] **Step 1: Write the failing tests**

```go
func TestGoalSlug(t *testing.T) {
	for in, want := range map[string]string{"CP/M 2.2 boot": "cp-m-2-2-boot", "../x": "x", "  ": "goal", "Ünïcode": "n-code"} {
		if got := goalSlug(in); got != want { t.Errorf("%q: %q want %q", in, got, want) }
	}
}
func TestGoalDirsAndNumber(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(d+"/goals/02-cpm", 0755); os.MkdirAll(d+"/goals/01-i8080", 0755); os.WriteFile(d+"/goals/README", nil, 0644)
	if g := goalDirs(d); len(g) != 2 || filepath.Base(g[0]) != "01-i8080" { t.Fatal(g) }
	if n := nextGoalNumber(d); n != 3 { t.Fatal(n) }
}
func TestAcceptanceChecksReadGoalPlans(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(d+"/goals/01-x", 0755)
	os.WriteFile(d+"/goals/01-x/PLAN.md", []byte("- [x] M1 old (check: `./checks/m01.sh`)\n- [x] M2 note (check: `grep -q x NOTES.md`)\n"), 0644)
	cs := acceptanceChecks(d)
	if len(cs) != 1 || cs[0].Cmd != "./checks/m01.sh" { t.Fatalf("%+v", cs) }
}
```

- [ ] **Step 2: Run** `go test -run 'TestGoalSlug|TestGoalDirsAndNumber|TestAcceptanceChecksReadGoalPlans' .` — Expected: FAIL (undefined: goalSlug).

- [ ] **Step 3: Implement in `goals.go`**
  - `goalSlug`: lowercase, every run of characters outside `[a-z0-9]` becomes one `-`, trim `-`, cut to 30 chars, empty → `"goal"`.
  - `goalDirs`: entries of `repo/goals` that are dirs matching `^\d{2}-[a-z0-9-]+$`, sorted.
  - `nextGoalNumber`: 1 + highest NN (1 when none).
  - `goalsNote = " goals/ holds this project's finished goals (goals/NN-<name>/GOAL.md, PLAN.md, RESULT.md): grep it when history matters, never read it whole, and never treat its milestones as the current ones."`
  - In `acceptanceChecks`, add every `goalDirs(repo)[i]+"/PLAN.md"` to the files it scans, before `/PLAN-archive.md` (paths are absolute there, so build them without the `repo+` prefix the loop uses today).
  - Append `goalsNote` to the increment prompt (next to `milestoneSessionNote`) only when `len(goalDirs(repo)) > 0`.

- [ ] **Step 4: Run** `go test ./...` — Expected: ok.
- [ ] **Step 5: Commit** `loop: goal folders under goals/ and the DONE gate reads their plans`

### Task 2: `openloop next-goal`

**Files:**
- Modify: `goals.go`, `goals_test.go`, `main.go` (subcommand dispatch next to `os.Args[1] == "gate"`)

**Interfaces:**
- Consumes: Task 1 (`goalSlug`, `nextGoalNumber`); existing `prSummary(items []planItem, commits int) string`, `planWithArchive(repo string) []planItem`, `gitDirty(repo string) bool`, `pushRemote() string`.
- Produces: `startNextGoal(repo, goalDir string) (branch string, err error)`; `resultNote(repo, branch, prURL string) string`; `var goalFiles = []string{"GOAL.md","REFERENCES.md","ACCEPTANCE.md","PLAN.md","PLAN-archive.md","HINTS.md","DIRECTION.md"}`.

- [ ] **Step 1: Write the failing tests** (build a temp repo with a bare `origin`, one commit on `main`, then a branch `openloop/2026-01-01-r1` with GOAL.md "old goal", PLAN.md `- [x] M1 a (check: `true`)`, PLAN-archive.md, ACCEPTANCE.md, HINTS.md `## M1`, DONE, MILESTONE-MET; a goal dir with GOAL.md "# Goal\nnew"; a fake `gh` that prints `MERGED` for `pr view` and `https://example.invalid/pr/1` for `--json url`)

```go
func TestNextGoalMovesTheOldGoal(t *testing.T) {
	// ... setup as above, old branch merged into origin/main ...
	br, err := startNextGoal(repo, goalDir)
	if err != nil || !strings.HasPrefix(br, "openloop/") || !strings.HasSuffix(br, "-new") { t.Fatal(br, err) }
	for _, f := range []string{"GOAL.md", "PLAN.md", "ACCEPTANCE.md", "HINTS.md", "RESULT.md"} {
		if _, e := os.Stat(repo + "/goals/01-old-goal/" + f); e != nil { t.Error(f, e) }
	}
	for _, f := range []string{"DONE", "MILESTONE-MET", "PLAN.md", "ACCEPTANCE.md", "HINTS.md", "PLAN-archive.md"} {
		if _, e := os.Stat(repo + "/" + f); e == nil { t.Error("left at root:", f) }
	}
	if b, _ := os.ReadFile(repo + "/GOAL.md"); !strings.Contains(string(b), "new") { t.Error("new goal not in place") }
	if gitDirty(repo) { t.Error("not committed") }
}
func TestNextGoalRefusesDirty(t *testing.T)            { /* write an untracked file; err != nil; goals/ does not exist */ }
func TestNextGoalUnmergedBranchesFromRun(t *testing.T) { /* fake gh prints OPEN; new branch's parent is the old branch head */ }
```

- [ ] **Step 2: Run** `go test -run TestNextGoal .` — Expected: FAIL (undefined: startNextGoal).

- [ ] **Step 3: Implement `startNextGoal` in `goals.go`**, in this order:
  1. Error if `gitDirty(repo)`, or the loop's run marker `runMarker(repo)` exists, or `goalDir/GOAL.md` is missing.
  2. Old slug: `goalSlug` of GOAL.md's first non-heading, non-empty line; NN from `nextGoalNumber`. Folder `goals/NN-slug`.
  3. PR state: `gh pr view <current branch> --json state,url --jq '.state+" "+.url'` (Dir = repo). Base = `pushRemote()+"/"+<default branch>` (same lookup as `finish()` in review.go) when MERGED, else the current branch. Fetch first.
  4. `git mv` each existing `goalFiles` entry into the folder (PLAN-archive.md is appended to the folder's PLAN.md, then removed); write `RESULT.md` via `resultNote`; `git rm` DONE and MILESTONE-MET if tracked.
  5. Commit that on the current branch ("goal: archive <slug>"), then `git checkout -b openloop/<YYYY-MM-DD>-<new slug> <base>` and, when base is the default branch, `git checkout <old branch> -- goals/` to bring the archive over.
  6. Copy `GOAL.md`, `REFERENCES.md`, `LICENSES.md` (those present) from goalDir; commit "goal: <new slug>". Return the branch.
  7. Move the old goal's evidence: every file in `.git/openloop-evidence/` (not in git) moves to
     `.git/openloop-evidence/goals/NN-<old slug>/`, so the new goal starts with an empty evidence folder. The Proof page
     already lists the old goal's checks under "Earlier goals" (`proofRow.Earlier`, view.go `goalChange`); Task 6 adds
     the moved evidence there per goal folder (`/evidence/goals/NN-slug/<file>`).
  - `resultNote`: `# Result\n\nFinished: <date>\nBranch: <branch>\nPR: <url or none>\n\n` + `prSummary(planWithArchive(repo), commits)`.
  - CLI: `openloop next-goal <repo> <goal-dir>` prints the branch or the error (exit 1).

- [ ] **Step 4: Run** `go test ./...` — Expected: ok.
- [ ] **Step 5: Commit** `loop: openloop next-goal archives the finished goal and starts the next on a new branch`

### Task 3: Tag a release when a goal's PR is merged

**Files:**
- Modify: `goals.go`, `goals_test.go`, `main.go` (call at loop start, after `restoreBackup`/branch setup; and in `startNextGoal` before step 5 when MERGED)

**Interfaces:**
- Produces: `projectVersion(repo string) string` (`""` when none); `tagMergedGoal(repo string, log *logger) string` (returns the tag pushed, or `""`).

- [ ] **Step 1: Write the failing tests**

```go
func TestProjectVersion(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/Cargo.toml", []byte("[workspace.package]\nversion = \"0.3.1\"\n"), 0644)
	if v := projectVersion(d); v != "0.3.1" { t.Fatal(v) }
	os.Remove(d + "/Cargo.toml"); os.WriteFile(d+"/package.json", []byte(`{"version": "1.2.0"}`), 0644)
	if v := projectVersion(d); v != "1.2.0" { t.Fatal(v) }
}
func TestTagMergedGoal(t *testing.T) { /* fake gh: `pr list --state merged --head <branch>` prints the merge sha; tag v0.3.1 lands on that sha in the bare origin; a second call returns "" (tag exists) */ }
```

- [ ] **Step 2: Run** `go test -run 'TestProjectVersion|TestTagMergedGoal' .` — Expected: FAIL.
- [ ] **Step 3: Implement.** `projectVersion`: first `version = "x"` under `[package]` or `[workspace.package]` in Cargo.toml, else `"version"` in package.json, else `""`. `tagMergedGoal`: only when the current branch's PR is MERGED (it needs the merge commit); tag name `v<version>`, or `goal-NN` (NN = `nextGoalNumber(repo)-1`, min 1) when no version; skip if `git ls-remote --tags origin <tag>` finds it; `git tag <tag> <merge sha>` then `git -c core.hooksPath=/dev/null push origin <tag>`; log `released <tag> (goal PR merged)`. Never when `pushRemote()=="none"`.
- [ ] **Step 4: Run** `go test ./...` — Expected: ok.
- [ ] **Step 5: Commit** `loop: tag a release when a finished goal's PR is merged`

### Task 4: Tools from used projects

**Files:**
- Create: `uses.go`, `uses_test.go`
- Modify: `main.go` (call `refreshTools` at loop start and inside `if ciDue {` next to `finish(repo, log)`)

**Interfaces:**
- Consumes: existing `ghSlug(repo string) string` (ci.go) — here applied to a remote URL via a new helper.
- Produces: `projectsDir() string` (`$OPENLOOP_PROJECTS_DIR`, else `os.UserConfigDir()+"/openloop/projects"`); `projectEnv(name string) map[string]string` (parses `<name>.env`, `KEY=VALUE` lines); `usedProjects() []string` (from `OPENLOOP_USES`, comma-separated, names matching `^[a-z0-9][a-z0-9-]{0,40}$`); `refreshTools(repo string, log *logger)`.

- [ ] **Step 1: Write the failing tests**

```go
func TestRefreshToolsNoRelease(t *testing.T) {
	// OPENLOOP_PROJECTS_DIR with chip.env (PROJECT_REMOTE_URL=git@github.com:o/chip.git), OPENLOOP_USES=chip,
	// fake gh: `release view` exits 1
	refreshTools(repo, log)
	b, _ := os.ReadFile(repo + "/TOOLS.md")
	if !strings.Contains(string(b), "chip: no release yet") { t.Fatal(string(b)) }
}
func TestRefreshToolsDownloads(t *testing.T) {
	// fake gh: `release view` prints "v0.2.0"; `release download` writes chip-linux-x86_64 and README.md into -D dir
	refreshTools(repo, log)
	b, _ := os.ReadFile(repo + "/TOOLS.md")
	if !strings.Contains(string(b), "chip v0.2.0: .git/openloop-tools/chip/") { t.Fatal(string(b)) }
	// a second call with the same version does not download again (fake gh counts calls)
}
```

- [ ] **Step 2: Run** `go test -run TestRefreshTools .` — Expected: FAIL.
- [ ] **Step 3: Implement `refreshTools`.** Per used project: slug from its `PROJECT_REMOTE_URL` (`git@github.com:o/r.git` or `https://github.com/o/r`); `gh release view -R <slug> --json tagName --jq .tagName`; if unchanged from `.git/openloop-tools/<p>/VERSION`, skip; else `gh release download -R <slug> --pattern '*linux*' --pattern 'README*' -D .git/openloop-tools/<p> --clobber`, chmod +x the binaries, write VERSION. Rewrite one block in TOOLS.md between `<!-- openloop:uses -->` and `<!-- /openloop:uses -->`: a line per project `- <p> <tag>: .git/openloop-tools/<p>/<binary> (its README is next to it; report its bugs in UPSTREAM.md)` or `- <p>: no release yet`. Commit TOOLS.md only if it changed ("openloop: tools from used projects").
- [ ] **Step 4: Run** `go test ./...` — Expected: ok.
- [ ] **Step 5: Commit** `loop: used projects' released binaries as tools`

### Task 5: Upstream tickets

**Files:**
- Modify: `uses.go`, `uses_test.go`, `main.go` (call `fileUpstream(repo, log)` at the top of the main loop, right after `applyInbox`; add `upstreamNote` to the increment prompt when `len(usedProjects()) > 0`)

**Interfaces:**
- Consumes: Task 4 (`usedProjects`, `projectEnv`); existing `queueInbox(repo string, it inboxItem) error`, `inboxItem{Kind, ID, Text}`.
- Produces: `fileUpstream(repo string, log *logger) int` (number filed); `const upstreamNote string`.

- [ ] **Step 1: Write the failing tests**

```go
func TestFileUpstream(t *testing.T) {
	// used project chip with REPO=<temp repo B>; UPSTREAM.md in A:
	// "- [ ] chip: 8XY6 shifts wrong | repro: chip8 t.ch8 | expected: V0=2 | got: V0=4\n"
	if n := fileUpstream(a, log); n != 1 { t.Fatal(n) }
	ents, _ := os.ReadDir(b + "/.git/openloop-inbox")
	// one json: Kind "bug", ID "normal", Text starts "from project a: 8XY6 shifts wrong"
	// UPSTREAM.md line now starts "- [~] chip:" and ends "-> filed <YYYY-MM-DD>"
	// a second call files nothing
}
func TestFileUpstreamUnknownProject(t *testing.T) { /* "- [ ] other: x | ..." with OPENLOOP_USES=chip: 0 filed, line unchanged */ }
func TestFileUpstreamCap(t *testing.T)            { /* 3 lines already "- [~] chip:", a 4th "- [ ] chip:" is not filed */ }
```

- [ ] **Step 2: Run** `go test -run TestFileUpstream .` — Expected: FAIL.
- [ ] **Step 3: Implement.** Parse lines `^- \[ \] ([a-z0-9-]+): (.+)$`; project must be in `usedProjects()` and have a `REPO` with a `.git`; at most 3 `- [~] <p>:` lines open per project; skip a title already present in another line. Text: `from project <this project>: <rest of line>` (cut to 4000 chars). Mark the line `- [~] ... -> filed <date>`; commit UPSTREAM.md ("openloop: filed upstream ticket(s)"). The used project's own loop is started by the web UI only; the loop does not start other units (log `filed on <p>; start its loop to fix it` when its run marker is absent).
  - `upstreamNote = " If a tool from a used project (TOOLS.md, .git/openloop-tools/) behaves wrongly, do not work around it silently: add one line to UPSTREAM.md: `- [ ] <project>: <title> | repro: <command> | expected: ... | got: ...`, park the blocked work as `later:` in NOTES.md and go on. Never edit the other project."`
- [ ] **Step 4: Run** `go test ./...` — Expected: ok.
- [ ] **Step 5: Commit** `loop: a project files bugs on the projects it uses`

### Task 6: Web UI and API

**Files:**
- Modify: `control.go` (new method + route next to `/inbox`; `projView`), `control_test.go`, `web/src/` (project page). Note: `web/src/` had uncommitted changes from another session on 2026-12-13: `git status web/` first and do not overwrite them.

**Interfaces:**
- Consumes: Task 2 `startNextGoal`; Task 4 `projectEnv`.
- Produces: `func (c *controller) nextGoal(name, brief string) (map[string]any, error)`; route `POST /api/projects/{name}/next-goal` (body `{brief}`); `projView` fields `Goals []goalView` (`{NN, Slug, Finished, PR string}` from each `goals/*/RESULT.md`), `Uses []string`, `UsedBy []string`.

- [ ] **Step 1: Write the failing test** `TestNextGoalAPI`: stopped project with a clean repo → 200, `msg` contains the new branch, the unit start was requested (the controller's fake `Sys` records `start openloop@<name>`); running project → 409 "stop the loop first".
- [ ] **Step 2: Run** `go test -run TestNextGoalAPI .` — Expected: FAIL.
- [ ] **Step 3: Implement.** Brief rules as `create` (20–16000 chars); write it to a temp dir as GOAL.md; `startNextGoal`; set `OPENLOOP_GOAL=<slug>` in the env file; `c.start(name)`; audit log entry `next-goal`. Vue: a "Start next goal" textarea + button on the project page (shown when the loop is not running), a goal history list, and uses/used-by links.
- [ ] **Step 4: Run** `go test ./... && (cd web && npm test && npm run build)` — Expected: ok.
- [ ] **Step 5: Commit** `web: start the next goal, goal history, uses/used-by`

### Task 7: Migrate qwen8080 (operator step, after deploy)

- [ ] On the VM, with `openloop@qwen8080` running the CP/M goal: do **not** stop it. At its next goal change (or by hand between runs): `git mv docs/i8080-run goals/01-i8080`, move the i8080 section of PLAN-archive.md (everything before `## Last items of the i8080 run` inclusive) into `goals/01-i8080/PLAN.md`, write its RESULT.md (finished 2026-12-13, PR https://github.com/maestroi/Qwen8080/pull/2), commit. Then `openloop gate` must still pass.
