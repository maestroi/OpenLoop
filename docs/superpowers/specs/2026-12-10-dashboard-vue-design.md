# OpenLoop dashboard: Vue + live updates (design)

Date: 2026-12-10. Status: approved by the user 2026-12-10.

## Intent

The web dashboard is how the user watches and steers long unattended runs. Today it is server-rendered Go templates
(`serve.go`) that reload the whole page every 15 s. It is hard to read: evidence frames take most of the screen with no
labels or duplicates removed, stats and the Restart button appear twice, the current task is shown at the top but not
streamed, runtime figures are scattered, and the log sits at the bottom. The user wants to open a project and see at a
glance: **where it is, what it is doing right now, what it just did, and how much is left**. Then: steer it (tickets),
inspect proof, and read or copy raw logs and files to share with Claude or other agents.

## Goals

- One project page, "Overview", laid out as approved mockup **A1** (wide screen, symmetrical):
  - Header strip: project name, state (running / stopped / done / waiting for model), model ladder; progress bar with
    done / open / blocked counts and one chip per milestone (done, in progress, not started); four quick stats
    (uptime, greens this run, cap aborts this run, median context of green increments).
  - Three equal columns: **Now** (role, increment, attempt, elapsed, context vs cap bar, last tool calls streaming,
    "builds on" line when the prompt carries a handoff), **Plan** (now / next 2-3 / counts, tickets with a "new ticket"
    button), **Proof** (the check for the current milestone: our frame next to the reference, its metric).
  - Below, split in half: **Timeline** (greens, failures, cap aborts, handoffs, lead re-plans, curates; newest first)
    and **Log** (last ~50 lines, live, follow toggle).
- Top bar pages: **Overview · Proof · Logs · Plan · Files · Settings**.
  - **Proof**: one row per check, latest result only: name, state (pass / ratchet with metric and trend / fail),
    ours and reference side by side, when it last changed; history and a diff overlay on click. Reports (UX/text
    evidence) as one row with the finding. Frames that belong to no check are folded away behind "show".
  - **Logs**: raw `openloop.log` live with follow, "errors only", time range; copy selection, copy last 200 lines,
    download. **Session transcript** view: tool calls, outputs and replies of any session, read from opencode's
    history; secrets redacted before they leave the server.
  - **Plan**: the plan rendered (finished items collapsible), tickets with their state, the steer form (hint / add /
    skip / ticket with urgency). The form never loses input to a refresh (there are no reloads).
  - **Files**: the existing fixed allow-list of project files (GOAL, ACCEPTANCE, PLAN, NOTES, LESSONS, HINTS, TICKETS,
    CHECKS, REFERENCES, DIRECTION, TOOLS, openloop.log) raw, with copy and download per file.
  - **Settings**: what the current Project tab holds (path, endpoints up/down, rev, ladder editor, start / stop /
    restart with confirm). Restart appears only here and in the header, once.
- The projects list page (`/projects`) gets the same look: one card per project with state, progress bar, now line.
- Live updates over **SSE**: every panel updates in place; no full page reloads anywhere.

## Non-goals (this project)

- New-project flow redesign (structured wizard) — next project; the existing create wizard keeps working as is.
- Archive / rename projects — project after that.
- Benchmarks / run comparison pages — later.
- Running the UI or projects in containers, orchestration, editing the opencode config from the UI — later. The user prefers
  Docker containers (repeatable, no version drift, easy to share) and wants that as the next direction; this project
  prepares for it with the multi-stage Dockerfile but keeps the web service running as today.
- Mobile layout beyond "does not break" (the user is on a large screen).

## Anti-goals

- No Node.js or npm on the VM, ever; no new runtime dependency there. Still one `openloop` binary.
- Do not weaken auth: viewer vs admin roles, token cookie, loopback-only when no token, CSRF header on POSTs all
  stay exactly as strict as now. Steering and start/stop stay admin-only.
- Never serve a path the client chose (Files and evidence stay allow-listed / name-validated as today).
- Never send secrets to the browser (transcripts and logs go through the existing `redact`).
- The `openloop` VM account must not be put in the `docker` group (it runs model-written code; docker group is root).

## Constraints (from the codebase and VM)

- Go 1.2x stdlib server in `serve.go` / `control.go` / `live.go`; JSON control API already exists
  (`POST /api/projects/{name}/{start,stop,restart,inbox,ladder,connect,assets}`, `POST /api/projects`, `GET /api/models`).
  There are **no JSON read endpoints** today; all read data is rendered into HTML by `viewOf(repo)`.
- Live data sources already on disk: `.git/openloop-live.json` (current session: role, model, increment, steps, tools,
  ctx, last calls; written on every event), `openloop.log`, `PLAN.md`, `TICKETS.md`, `.git/openloop-checks`
  (check name → last commit it passed), `.git/openloop-evidence/` (frames and text), `.git/openloop-ref/` (references),
  opencode's SQLite db `~/.local/share/opencode/opencode.db` (`session_v2`, `session_part`) for transcripts.
- Deploy: `deploy/deploy.sh` (laptop) does `git archive HEAD` into a temp dir, rsyncs it to the VM, runs
  `openloopctl update` there, which builds Go and restarts the web service. The VM has Docker but the `openloop` user
  cannot use it; the laptop can.
- CI (`.github/workflows/ci.yml`) runs Go tests; it must keep passing without a frontend build.

## Approaches considered

1. **Vue 3 + Vite single-file components, built in Docker on the laptop, embedded in the Go binary (chosen).**
   Proper components for a UI that will grow (wizard, settings, benchmarks). Cost: a frontend build step and a Docker
   dependency on the deploying machine.
2. Vue with no build step (vendored `vue.esm-browser.js`, components as plain JS modules, embedded). No new tooling,
   but no SFCs; gets clumsy as pages grow.
3. Keep Go templates, add SSE + htmx. Smallest change, but keeps the structure the user is unhappy with and is not
   what was asked.

The user picked 1. Building on the VM was considered and rejected: it would need the `openloop` account in the `docker`
group (root-equivalent for the account running model code).

## Design

### Frontend

- `web/` at the repo root: Vue 3 + Vite + vue-router (history routes `/p/<name>/{overview,proof,logs,plan,files,settings}`,
  `/projects`, `/login` stays server-rendered). Plain CSS with the current dark palette; no UI kit required.
- One SSE connection per open project page: `GET /api/projects/{name}/events` (see below). A small store holds the
  project state; panels render from it. Initial state comes from `GET /api/projects/{name}` so the page is complete
  before the first event.
- `npm run build` writes `web/dist/`. Go embeds it with `//go:embed web/dist` (a committed placeholder
  `web/dist/index.html` saying "frontend not built" keeps `go build` and CI working without Node; the real build
  overwrites it in the deploy temp dir). Unknown non-API paths serve `index.html` (SPA fallback).

### Backend (Go)

Read API (GET, viewer role; JSON):
- `/api/projects` — list: name, state, progress counts, now line.
- `/api/projects/{name}` — everything the Overview needs: header (state, ladder, rev, uptime, counts, milestones,
  stats), now (live.json + "builds on" flag), plan summary (now / next / counts), tickets, proof summary (current
  milestone's check), timeline (last N events parsed from the log), log tail.
- `/api/projects/{name}/plan` — parsed plan items (id, text, state, depth) and tickets.
- `/api/projects/{name}/proof` — checks with latest result and their evidence/reference file names.
- `/api/projects/{name}/log?since=&lines=&errors=1` — raw lines (redacted).
- `/api/projects/{name}/sessions` and `/sessions/{id}` — transcript list and one transcript (tool calls with input and a
  capped output, assistant text), redacted. Source: opencode's own CLI, `opencode session list` (run in the project
  directory) and `opencode session export <id>` (JSON), so Go needs no SQLite driver and the VM no new tool. The loop
  also writes each session's id into its per-session log line (`… | session ses_…`), so timeline entries link straight
  to their transcript. Only ids that belong to the project's directory are served.
- `/api/projects/{name}/files/{key}` — raw allow-listed file (existing `viewable` list + TICKETS.md).
- Evidence images keep their existing validated endpoint (PPM → PNG conversion stays server-side).

SSE `GET /api/projects/{name}/events` (viewer role): server polls the on-disk sources (live.json mtime, log size,
PLAN/TICKETS/evidence mtimes) about once a second per connected project and pushes typed events:
`now` (live state), `log` (new lines), `timeline` (new parsed events), `plan` (summary changed), `proof` (evidence
or check state changed), `state` (running/stopped/done). Heartbeat comment every 15 s. Polling files keeps the loop
process unchanged and works for loops started outside the web service.

Milestones for the header come from a milestone ↔ check link that this project adds on the loop side:
- the ACCEPTANCE.md prompt asks for milestones labelled `M1`, `M2`, … (existing projects already mostly use this);
- CHECKS.md bullets name their milestone in a tag, e.g. `- **flags-ratchet** (M4): \`cmd\``; the lead prompt asks for it
  when it adds or edits checks.
- A milestone is done when all its tagged checks pass, in progress when some pass or it is the first not-done one,
  otherwise not started. The **current milestone** is the first not-done one; the Overview Proof card shows its check.
- Projects whose ACCEPTANCE.md has no `M<n>` lines show no chip row, and the Proof card falls back to the most recently
  changed check.

### Proof labelling (loop side)

- The loop records each CHECKS.md run result in a **new sibling file** `.git/openloop-check-runs.jsonl` (append-only:
  check, commit, time, pass/fail, metric if the check prints `metric: <n>`, last output tail). `.git/openloop-checks`
  stays untouched (the regression bisect reads it). This file is also the Proof page's **history**: result and metric
  over time, shown as a small list/trend per check. No image history (frames are not kept).
- Evidence frame naming convention taught in the increment prompt and the generic playbook:
  `.git/openloop-evidence/<check-slug>.png|ppm` for our frame, `<check-slug>.ref.png` for the reference,
  `<check-slug>.txt` for a text report. The Proof page joins checks to files by slug; anything else is "unlabelled".
- Old frames are replaced, not accumulated (latest only).
- The loop-side labelling ships in this project, before the Proof page. Existing projects show their current frames as
  "unlabelled" (folded) until the next lead run, whose prompt asks it to rename the evidence its checks produce to the
  convention.

### Build and deploy

- A repo-root multi-stage `Dockerfile` (pinned base images by digest): stage 1 `node` builds `web/dist`; stage 2
  `golang` builds the `openloop` binary with the UI embedded. `deploy/deploy.sh` runs the frontend stage on the laptop
  (`docker build --target web --output …`) into the temp dir after `git archive HEAD`, then rsyncs as today; the deploy
  fails if the build fails. No change on the VM. Same image, same versions on every machine; the final stage is the
  starting point for running OpenLoop itself in a container later.
- `web/package-lock.json` committed; `web/node_modules` and real build output gitignored (except the placeholder).
- CI: the test job stays Go-only (placeholder). The release job builds the frontend (setup-node, `npm ci && npm run
  build`) before `go build`, so released binaries carry the real UI.

### Removal

The old template dashboard (`viewOf`, the big HTML templates and inline JS in `serve.go`) is removed in one cutover once
the new pages cover it; login stays server-rendered. Existing JSON control endpoints are reused unchanged. Old links
`/?r=<index>` redirect to `/p/<name>`. Projects are addressed by name: the managed project name (projects dir), or for
`openloop serve <repo>…` the directory base name, de-duplicated with `-2`, `-3` on collision.
The old **Sessions** pane (per-role averages: model, n, avg time, tok/s, ctx) moves to the Logs page as a "Sessions"
section next to the transcript list.

### Testing

- Go: unit tests for every read endpoint (shape, auth roles, redaction, allow-list), SSE emits `now` and `log` on file
  changes, the SPA fallback, and the placeholder build. Existing control/inbox tests stay.
- Frontend: a few component tests (Vitest) for the panels that parse data (timeline, milestones chips, proof rows)
  run in the same Docker build step; plus one end-to-end smoke run by the deployer against the VM (`/login` 200, the
  overview of a running project shows a "now" event within 5 s).

## Decided by the user

- Option 1 (Vue + Vite in Docker, embedded). Layout A1, symmetrical, wide screen. Proof and raw Logs as their own
  pages; Files page stays; copy/download for sharing logs and files with agents.
- Priorities: project state first, then steering (tickets), later benchmarks.

## Calls made by Claude (user may override)

- Build on the laptop, not the VM (docker group risk, see anti-goals).
- SSE by polling files on the server, not by changing the loop process.
- vue-router history routes under `/p/<name>/…`; login stays server-rendered.
- Evidence naming convention and a new per-check run log (sibling file), so Proof rows have labels and history.
- Milestones linked to checks by a `(M<n>)` tag in CHECKS.md; chips hidden when ACCEPTANCE.md has no `M<n>` lines.
- Transcripts via `opencode session export`, no SQLite dependency.
- Release CI builds the frontend; the test job does not.
- One cutover; `/?r=<n>` redirects; the Sessions averages move to the Logs page.

## Left to the builder

Component breakdown, CSS details, exact JSON field names, SSE event payload shapes, how the timeline parser maps log
lines to event kinds, transcript output caps.
