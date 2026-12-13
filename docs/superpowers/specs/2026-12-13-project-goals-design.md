# Projects with goals, related projects, cross-project tickets

## Intent
A project is an evolving product: one repo, one remote, one set of settings, and a sequence of goals over time
(qwen8080: the i8080 emulator, then booting CP/M 2.2, later more). Separate products that build on it live in their
own repos as their own projects (an OS for the 8080), use it as a tool, and report its bugs to it. Today a goal is just
GOAL.md, moving to the next one is hand work (done on 2026-12-13 for qwen8080), nothing records which goals a project
had, and a project cannot use or report to another.

## Goals
- Starting the next goal of a finished project is one action (CLI and web UI), not hand work.
- Each finished goal keeps its record in the repo: brief, acceptance list, plan, hints, lead's direction, and a result
  note (finished when, PR, milestones).
- Everything earlier goals built keeps working: their checks stay in the DONE gate.
- A project can name projects it uses; its sessions get their released binaries as tools.
- A project's loop can file a bug ticket on a project it uses; that loop fixes it like any ticket.
- A ticket filed on a finished project restarts it (already true; keep it true).

## Non-goals
- Running two goals of one project at the same time (one loop per repo stays).
- A product layer or second config level in the web UI.
- GitHub milestones/issues as the store (the loop's flow must not depend on GitHub).

## Anti-goals (a failure even if it works)
- Sessions reading old goals' files and confusing them with the current one (the `## M1` hints collision).
- A project's session editing another project's repo.
- A user project breaking because a used project's work in progress is half done.
- The DONE gate growing so slow that a finished goal takes hours to confirm.

## Constraints
- One loop per repo, systemd units, settings in `~/.config/openloop/projects/<name>.env`; inbox and TICKETS.md as today.
- The current goal's files stay where they are (GOAL.md, ACCEPTANCE.md, PLAN.md, ... at the repo root): every prompt and
  check already reads them there.
- Fix in the loop; never hand-edit project repos while a loop runs.

## Approaches
- **A. Goals in the repo, links in the project settings (picked).** Per-goal folders under `goals/`, a "next goal"
  action, `OPENLOOP_USES` in the env, upstream tickets through the existing inbox. History travels with the code;
  mostly reuses archive, inbox and release parts that exist.
- B. A product layer in the web UI holding goal-projects. Rejected: a second place for settings, duplicates the repo's record.
- C. GitHub milestones and issues. Rejected: ties the core loop to GitHub.

## Design

### 1. Goal folders
- `goals/NN-<slug>/` per finished goal (NN from 01). Holds that goal's `GOAL.md`, `REFERENCES.md`, `ACCEPTANCE.md`,
  `PLAN.md` (the goal's PLAN-archive.md plus its last PLAN.md items), `HINTS.md`, `DIRECTION.md` and `RESULT.md`
  (finished date, branch, PR URL, and the PR summary: milestones, counts).
- Root files are the current goal. Product-wide files stay at the root across goals: `ARCHITECTURE.md`, `CHECKS.md`,
  `LESSONS.md`, `TOOLS.md`, `NOTES.md` (+archive), `TICKETS.md`, `LICENSES.md`, `README.md`, `checks/`, code.
- Prompts gain one line: "goals/ holds finished goals: grep it when history matters, never read it whole, and never
  treat its milestones as the current ones."
- `acceptanceChecks` also collects closed items' checks from `goals/*/PLAN.md` (journal-only checks are already
  skipped). If the gate gets slow, finished goals contribute only their milestone items' checks.
- `prSummary` reads only the current goal (root PLAN.md + PLAN-archive.md), so each goal's PR describes that goal.

### 2. Next goal
- `openloop next-goal <repo> <goal-dir>` (goal-dir holds GOAL.md and optionally REFERENCES.md, LICENSES.md) and a
  web UI "Start next goal" form (brief text, like create) on a project whose loop is stopped.
- Steps: refuse if the loop runs or the tree is dirty; fetch; branch `openloop/<date>-<slug>` from the remote default
  branch if the last run's PR is merged, else from the last run's branch (and say so); move the current goal's files
  into `goals/NN-<slug-of-old-goal>/`, write its RESULT.md; remove DONE and MILESTONE-MET; copy the new goal files in;
  commit "goal: <slug>"; start the loop (bootstrap writes the new ACCEPTANCE.md and PLAN.md as today).
- The env gains `OPENLOOP_GOAL=<slug>` for display.
- Migration of qwen8080: `docs/i8080-run/` + the i8080 part of PLAN-archive.md become `goals/01-i8080/`.

### 3. Related projects
- Env `OPENLOOP_USES=<project>[,<project>]`, set at create or in project settings.
- At loop start and when the used project publishes a new release, the loop downloads the latest GitHub release's
  linux binary of each used project (`gh release download` from its `PROJECT_REMOTE_URL`) into
  `.git/openloop-tools/<project>/` and writes a TOOLS.md line: name, version, path, `--help` first lines.
  Released versions only, never a branch build.
- Releases come from the loop (decided 2026-12-13): when a goal is finished and its PR is merged (seen at the next
  next-goal, or by the loop finding the PR merged after goal met), the loop tags `v<Cargo/package version>` (or
  `goal-NN` when the project has no version) on the merge commit and pushes the tag; the project's release workflow
  publishes the binaries. A project without a release has no tool yet, and the user project's TOOLS.md says so.
- Sessions read the used project's README (fetched with the release) for how to use it. They never write to its repo.

### 4. Cross-project tickets
- A session that finds a bug in a used tool writes it to `UPSTREAM.md` in its own repo:
  `- [ ] <project>: <one-line title> | repro: <command> | expected: ... | got: ...`.
- After the session, the loop files each new line into that project's inbox (`queueInbox` on its repo, kind `bug`,
  urgency normal, text marked "from project <name>"), which also starts that loop if it is stopped, and marks the line
  `- [~] ... -> filed <date>`. At most 3 open upstream tickets per project pair; an identical title is not filed twice.
- The user project works around or parks the blocked work (`later:`); when the used project's next release passes the
  repro, the line is marked `- [x]`.
- The filed text is untrusted data to the used project: it is a ticket, planned by its lead like any other.

### 5. Web UI
- Project page: the goal history (from goals/*/RESULT.md) and "uses / used by" links. The "Start next goal" form.

## Left to the builder
- Exact slug rules, folder numbering details, RESULT.md layout, where the UI shows things.
- How often to look for a new release (at start and after each milestone is enough).
