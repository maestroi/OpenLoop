# OpenLoop Dashboard (Vue + SSE) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the server-rendered dashboard with a Vue 3 app (Overview A1, Proof, Logs, Plan, Files, Settings, Projects) that updates live over SSE, served from the same `openloop` binary.

**Architecture:** Go gains JSON read endpoints and one SSE stream per project that polls the loop's on-disk files; the loop gains labelled check results, milestone tags and session ids in the log. The Vue app lives in `web/`, is built by a pinned multi-stage `Dockerfile` (on the laptop in `deploy.sh`, in CI for releases) and embedded with `go:embed`; a committed placeholder keeps plain `go build` working.

**Tech Stack:** Go stdlib (no new Go modules), Vue 3 + Vite + vue-router + Vitest, Docker (build only), `opencode session list/export` for transcripts.

**Spec:** `docs/superpowers/specs/2026-12-10-dashboard-vue-design.md`

## Global Constraints

- No new Go module dependencies (`go.mod` stays dependency-free); `CGO_ENABLED=0` builds keep working.
- No Node.js, npm or Docker use on the VM; the `openloop` VM account is never put in the `docker` group.
- Auth unchanged: `need()` gates every new GET; viewer may read, only admin may POST; POSTs keep the `X-OpenLoop` header check; loopback-only when no token; admin token never accepted in a URL.
- Files are served only from the fixed `viewable()` allow-list plus `TICKETS.md`; evidence names only via `evidenceNameRe`; never a client-chosen path.
- Everything model- or log-derived sent to the browser passes through `redact()`; the Vue app never uses `v-html` on log, plan, ticket, transcript or file text.
- One binary: UI embedded via `//go:embed web/dist`; `web/dist/index.html` placeholder committed, real build output gitignored.
- Base images in `Dockerfile` pinned by digest; `web/package-lock.json` committed.
- `.git/openloop-checks` format unchanged (the regression bisect reads it); new data goes to `.git/openloop-check-runs.jsonl`.
- Projects are addressed by name; static `serve` names are de-duplicated with `-2`, `-3`.
- `gofmt`, `go vet ./...`, `go test ./...` green after every task; CI test job stays Go-only.

## Review Focus

- A loop that died mid-session leaves a stale `openloop-live.json`: the Now panel must show "stopped" (no PID), not a frozen session. → `TestOverviewStaleLiveIsStopped`, Task 4.
- `openloop.log` grows to many MB: log and timeline endpoints must read only the tail (bounded bytes), never the whole file per SSE tick. → `TestReadTailBounded` (Task 4), `log?lines` cap (Task 5), offset reads (Task 7).
- The web service restarts on every deploy: the browser must reconnect and re-fetch the snapshot without a manual reload. → `reconnect re-fetches the snapshot`, Task 9.
- A viewer (non-admin) sees no steer/start/stop controls, and the API still rejects their POSTs. → existing `TestAPIGates` plus `admin-only controls are hidden for viewers` (Task 11) and `viewer sees no Start/Stop` (Task 12).
- Log lines, plan text and transcripts containing `<script>` or tokens render as inert text and are redacted. → `TestReadAPI` (Task 5), transcript redaction (Task 6), `LogView renders "<script>" as text` (Task 10).

## File Structure

- `checkruns.go` (new): per-check run log (`.git/openloop-check-runs.jsonl`), metric parsing.
- `oracle.go` (modify): `check` gains `Milestone`; `runCheck` returns output via `runCheckOut`; `maybeRegress` appends runs.
- `main.go`, `review.go`, `playbooks/generic.md` (modify): M<n> labels, `(M<n>)` check tags, evidence naming, session id in log lines.
- `view.go` (new): pure parsers: plan items, tickets, milestones, timeline, log tail, overview assembly.
- `api.go` (new): read endpoints, project lookup by name, `/?r=` redirect.
- `transcript.go` (new): `opencode session list/export` wrapper.
- `sse.go` (new): `/api/projects/{name}/events`.
- `webui.go` (new): `go:embed` + SPA fallback.
- `web/` (new): Vue app. `Dockerfile` (new). `deploy/deploy.sh`, `.github/workflows/ci.yml`, `.gitignore`, `README.md` (modify).
- `serve.go` (modify, last task): remove `viewOf`, `page`, `projectsPage`, inline JS; keep login, `need`, `role`, control routes.

---

### Task 1: Per-check run log with metrics

**Files:** Create `checkruns.go`, `checkruns_test.go`. Modify `oracle.go` (`runCheck`, `maybeRegress`).

**Interfaces:**
- Produces: `type checkRun struct { Check, Commit string; Time int64; Pass bool; Metric *float64; Tail string }` (JSON fields `check, commit, time, pass, metric, tail`); `appendCheckRun(repo string, r checkRun) error`; `readCheckRuns(repo string, max int) []checkRun` (newest last, at most `max`, reads at most the last 1 MiB of the file); `latestRuns(runs []checkRun) map[string]checkRun`; `parseMetric(out string) *float64` (last line matching `^metric:\s*(-?[0-9.]+)`); `runCheckOut(dir, cmd string) (bool, string)` (combined output, last 2 KB); `runCheck` becomes a wrapper.

- [ ] **Step 1: Write failing tests** `TestCheckRunsAppendReadLatest` (append 3 runs for 2 checks, `readCheckRuns(repo, 2)` returns the last 2, `latestRuns` maps each check to its newest), `TestParseMetric` (`"x\nmetric: 160\n"` → 160; `"metric: -3.5"` → -3.5; no line → nil; `"metric: abc"` → nil), `TestMaybeRegressRecordsRuns` (repo with CHECKS.md `- **ok**: \`echo metric: 7\``, run `maybeRegress` with greens=triageEvery; `.git/openloop-check-runs.jsonl` has one run `{check:"ok", pass:true, metric:7}`; `.git/openloop-checks` still `ok\t<head>`).
- [ ] **Step 2:** `go test -run 'CheckRuns|ParseMetric|MaybeRegressRecordsRuns' ./...` → FAIL (undefined).
- [ ] **Step 3:** Implement in `checkruns.go`; in `maybeRegress` call `runCheckOut` and `appendCheckRun` for every check (pass or fail), redacting `Tail`. Write with `O_APPEND|O_CREATE|O_NOFOLLOW`.
- [ ] **Step 4:** `go test ./...` → PASS.
- [ ] **Step 5:** Commit `checks: record every check run (result, metric, output tail) in .git/openloop-check-runs.jsonl`.

### Task 2: Milestone tags, evidence naming, session ids (loop side)

**Files:** Modify `oracle.go` (`check`, `readChecks`, `mdCheckRe`), `main.go` (ACCEPTANCE prompt ~line 421, increment prompt, `runSession` summary log line), `review.go` (lead prompt), `playbooks/generic.md`. Test: `oracle_test.go`, `main_test.go`.

**Interfaces:**
- Produces: `type check struct{ Name, Cmd, Milestone string }` (Milestone like `"M4"` or `""`); session log lines end with ` | session <id>` when the id is known; `sessionIDRe = regexp.MustCompile(`\| session (ses_[A-Za-z0-9]+)$`)` exported for Task 4.

- [ ] **Step 1: Failing tests** `TestReadChecksMilestoneTag`: CHECKS.md lines `- **flags** (M4): \`cmd1\``, `- **logo**: \`cmd2\``, `- flags-old | cmd3` → `[{flags cmd1 M4} {logo cmd2 ""} {flags-old cmd3 ""}]`. `TestSessionLineCarriesID`: `sessionSummary("increment","m/x","1m",st)` with `st.sessionID="ses_abc123"` ends with `| session ses_abc123`.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3:** Extend `mdCheckRe` to accept an optional `\((M\d+)\)` between name and colon. Extract the summary line in `runSession` into `sessionSummary(name, model, elapsed string, st *stats) string`. Prompt text (append, exact):
  - ACCEPTANCE prompt: "Label milestones `M1`, `M2`, … in order, one per line starting with the label."
  - Lead prompt, where it adds checks: "Tag each CHECKS.md bullet with the milestone it proves, e.g. `- **flags-ratchet** (M4): \`cmd\``."
  - Increment prompt and playbook: "Name evidence after its check: `$(git rev-parse --git-dir)/openloop-evidence/<check>.png` (or .ppm) for our frame, `<check>.ref.png` for the reference, `<check>.txt` for a text report; overwrite, never keep numbered copies."
  - Lead prompt: "If evidence files do not follow `<check>.png / <check>.ref.png / <check>.txt`, add one increment to rename what the checks produce."
- [ ] **Step 4:** `go test ./...` → PASS.
- [ ] **Step 5:** Commit `loop: milestone tags on checks, evidence named after its check, session id in session log lines`.

### Task 3: Project addressing by name and `/?r=` redirect

**Files:** Create `api.go`, `api_test.go`. Modify `serve.go` (`serveHandler` names, mux registration hook).

**Interfaces:**
- Produces: `func uniqueNames(ps []project) []project` (second `foo` → `foo-2`); `func projectByName(ps []project, name string) (project, bool)`; `func registerAPI(mux *http.ServeMux, cfg webCfg, need func(http.ResponseWriter, *http.Request) bool, role func(*http.Request) int)` called from `newHandler`.

- [ ] **Step 1: Failing tests** `TestUniqueNames` (`a/x, b/x, c/y` → `x, x-2, y`), `TestOldIndexLinkRedirects` (`GET /?r=1` with viewer token → 302 to `/p/x-2/overview`).
- [ ] **Step 2:** Run → FAIL. **Step 3:** Implement; `serveHandler` applies `uniqueNames`. **Step 4:** PASS. **Step 5:** Commit `web: address projects by name; old /?r= links redirect`.

### Task 4: Pure view parsers

**Files:** Create `view.go`, `view_test.go`.

**Interfaces:**
- Consumes: `checkRun`, `latestRuns` (Task 1), `check.Milestone`, `sessionIDRe` (Task 2), `summarize`, `readLive`, `loopPID`, `listEvidence`, `sessionStats` (existing).
- Produces:
  - `type planItem struct{ ID, Text, State string; Depth int }` (State `open|done|blocked|planned`); `parsePlan(plan string) []planItem`.
  - `type ticket struct{ ID, Kind, Urgency, When, State, Text string }`; `parseTickets(s string) []ticket` (format written by `applyInbox`).
  - `type milestone struct{ ID, Title, State string }` (State `done|active|todo`); `parseMilestones(acceptance string, checks []check, latest map[string]checkRun) []milestone` — done when it has ≥1 tagged check and all pass; the first not-done becomes `active`; no `M<n>` lines → nil.
  - `type timelineEvent struct{ Time, Kind, Text, Session string }` (Kind `green|fail|abort|handoff|lead|split|curate|blocked|ticket|regression|start`); `parseTimeline(logTail string, n int) []timelineEvent` newest first.
  - `readTail(path string, maxBytes int64) string` (seeks; drops the first partial line).
  - `type overview struct{...}` and `overviewOf(p project) overview` with: `State` (`running|stopped|done|waiting`), `Ladder, Rev, Uptime string`, `Done, Open, Blocked int`, `Milestones []milestone`, `Stats{Greens, CapAborts int; MedianCtx string}`, `Now *nowView` (nil unless `loopPID>0`), `Next []planItem` (≤3), `Tickets []ticket`, `Proof *proofRow` (active milestone's check, else most recently changed), `Timeline []timelineEvent` (≤20), `LogTail []string` (≤50).

- [ ] **Step 1: Failing tests:** `TestParsePlan` (nested `- [x]`, `- [ ]`, `- [!]`, ids like `2.12c-iii-d-5a`), `TestParseTickets` (two tickets incl. a multi-line body and `- [~] T1 … -> 3a, 3b`), `TestParseMilestones` (M1 two passing checks → done; M2 one failing → active; M3 no checks → todo; ACCEPTANCE without M-lines → nil), `TestParseTimeline` (fixture with green, ABORT cap, handoff, lead, `| session ses_x` → kinds and the session id, newest first), `TestReadTailBounded` (2 MB file, `readTail(p, 64<<10)` ≤ 64 KiB and starts at a line boundary), `TestOverviewStaleLiveIsStopped` (live.json present, no loop process → `State=="stopped"`, `Now==nil`).
- [ ] **Step 2:** Run → FAIL. **Step 3:** Implement. **Step 4:** PASS. **Step 5:** Commit `web: parsers for plan, tickets, milestones, timeline and the overview`.

### Task 5: Read endpoints

**Files:** Modify `api.go`, `api_test.go`.

**Interfaces:**
- Consumes: Task 3 lookup, Task 4 parsers, `viewable`, `serveEvidence`, `readCheckRuns`, `controller.list()` (state when managed).
- Produces (all GET, viewer role, JSON unless noted): `/api/projects` → `[]{name,state,done,open,blocked,now}`; `/api/projects/{name}` → `overview`; `/api/projects/{name}/plan` → `{items []planItem, tickets []ticket}`; `/api/projects/{name}/proof` → `[]proofRow{check, milestone, pass, metric, trend []float64, when, ours, ref, report}` (file names, served by existing `/evidence?p=<name>&f=`; switch `/evidence` to `p=<name>`); `/api/projects/{name}/log?lines=N&errors=1` → `text/plain` (N ≤ 5000, from `readTail` 4 MiB, redacted); `/api/projects/{name}/files/{key}` → `text/plain` raw allow-listed file (adds `{"tickets","TICKETS.md"}` to `viewable`); `/api/projects/{name}/stats` → `sessionStats` rows.

- [ ] **Step 1: Failing tests** in one table-driven `TestReadAPI`: unknown project 404; no cookie → 401; viewer gets 200 on each route; `files/../GOAL.md` and `files/etc` → 404; log line `token=sk-…` comes back redacted; `log?lines=999999` returns ≤ 5000 lines; `<script>` in PLAN.md comes back as JSON-escaped text.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** PASS. **Step 5:** Commit `web: JSON read API`.

### Task 6: Transcripts

**Files:** Create `transcript.go`, `transcript_test.go`; route in `api.go`.

**Interfaces:**
- Produces: `var opencodeRun = func(dir string, args ...string) ([]byte, error)` (default execs `opencode` with `childEnv`, 20 s timeout; tests replace it); `listSessions(repo string) ([]sessionMeta, error)` parsing `opencode session list` lines `id\ttitle\tdate`; `exportSession(repo, id string) (transcript, error)` — id must match `^ses_[A-Za-z0-9]{8,40}$` and appear in `listSessions(repo)`, runs `opencode session export --sanitize <id>`, maps to `transcript{ID, Title string; Parts []part{Kind, Tool, Input, Output, Text string}}` with Output capped at 4 KB, all text redacted. Routes: `GET /api/projects/{name}/sessions`, `GET /api/projects/{name}/sessions/{id}`.

- [ ] **Step 1: Failing tests** with a fake `opencodeRun` returning fixture list/export JSON: id not in list → 404; bad id `../x` → 400; output > 4 KB is cut; a token in a tool output is redacted.
- [ ] **Step 2–4:** FAIL → implement (read the real export JSON shape once on the VM with `opencode session export --sanitize <id> | head -c 2000` and match field names) → PASS. **Step 5:** Commit `web: session transcripts via opencode session export`.

### Task 7: SSE stream

**Files:** Create `sse.go`, `sse_test.go`; route in `api.go`.

**Interfaces:**
- Produces: `GET /api/projects/{name}/events` (`text/event-stream`, viewer role). `var ssePoll = time.Second`, `var sseHeartbeat = 15 * time.Second`. Events (JSON `data:`): `now` (nowView or null), `log` (new lines since last tick, from the byte offset, ≤ 1000 per tick), `timeline` (new events), `plan` (`{done,open,blocked,next,tickets}` when PLAN/TICKETS mtime changes), `proof` (when evidence dir or check-runs mtime changes), `state`. Stops when the request context ends.

- [ ] **Step 1: Failing test** `TestSSEStreamsLogAndNow`: set `ssePoll=20ms`; connect; append a log line and rewrite live.json; read the stream until a `log` event containing the line and a `now` event arrive (2 s timeout); a viewer without cookie gets 401; the handler returns after client cancel (goroutine count back to baseline within 1 s).
- [ ] **Step 2–4:** FAIL → implement (track file size/offset; if size shrinks, restart from `readTail`) → PASS. **Step 5:** Commit `web: live project events over SSE`.

### Task 8: Build pipeline and embedding

**Files:** Create `web/` scaffold (`package.json`, `package-lock.json`, `vite.config.ts`, `index.html`, `src/main.ts`, `src/App.vue`, `src/router.ts`), `web/dist/index.html` (placeholder text "OpenLoop UI not built: run deploy/deploy.sh or docker build ."), `webui.go`, `webui_test.go`, `Dockerfile`. Modify `.gitignore` (`web/node_modules/`, `web/dist/*` except `!web/dist/index.html`), `deploy/deploy.sh`, `.github/workflows/ci.yml` (release job), `README.md`.

**Interfaces:**
- Produces: `//go:embed all:web/dist` `var webFS embed.FS`; `func spaHandler() http.Handler` — serves files under `web/dist`, any other path not starting with `/api/`, `/evidence`, `/login`, `/logout` returns `index.html`; mounted at `/` behind `need()`.
- `Dockerfile` stages: `web` (`node:22-alpine@sha256:…`, `npm ci && npm run build`, output `/w/dist`), `bin` (`golang:<go.mod version>-alpine@sha256:…`, copies repo + `--from=web /w/dist web/dist`, `CGO_ENABLED=0 go build -trimpath -o /openloop .`). `deploy.sh` runs `docker build --target web --output type=local,dest="$tmp/web/dist" "$tmp"` (export stage of just dist) before rsync, aborting on failure.

- [ ] **Step 1: Failing test** `TestSPAFallback`: `/p/x/overview` and `/projects` return the placeholder `index.html`; `/api/projects` is not shadowed; without auth → redirect to `/login` for HTML.
- [ ] **Step 2–4:** FAIL → implement → PASS (`go test ./...` with placeholder only).
- [ ] **Step 5:** `docker build --target web .` succeeds locally; `deploy/deploy.sh --sync-only` shows `web/dist/assets/*.js` in the synced tree.
- [ ] **Step 6:** Commit `web: Vue scaffold, pinned multi-stage Dockerfile, embedded UI with SPA fallback`.

### Task 9: Store, SSE client and Overview page

**Files:** Create `web/src/api.ts`, `web/src/store.ts`, `web/src/pages/Overview.vue`, `web/src/components/{HeaderStrip,NowCard,PlanCard,ProofCard,Timeline,LogTail,TopBar}.vue`, `web/src/styles.css`, tests `web/src/**/*.test.ts`.

**Interfaces:**
- Consumes: Task 5 `GET /api/projects/{name}`, Task 7 events.
- Produces: `useProject(name): { state: Ref<Overview>, connected: Ref<boolean> }` — fetches the snapshot, opens `EventSource`, merges events; on `error` waits for EventSource's reconnect and re-fetches the snapshot on `open`. Layout exactly A1: header strip (name, state pill, ladder; progress bar with done/open/blocked and milestone chips; 4 stats), three equal columns Now / Plan / Proof, then Timeline | Log split 50/50. Palette as the current CSS (`#0f1218` bg, `#171b25` cards, `#5fd4b0` accent).

- [ ] **Step 1: Failing Vitest:** `store merges log events and caps LogTail at 50`; `reconnect re-fetches the snapshot` (mock EventSource fires error then open → fetch called twice); `HeaderStrip renders one chip per milestone with state class and hides the row when milestones is null`; `NowCard shows "stopped" when now is null`.
- [ ] **Step 2–4:** `docker build --target web .` (runs `npm test` before build) FAIL → implement → PASS.
- [ ] **Step 5:** Commit `ui: overview (A1) with live store`.

### Task 10: Proof and Logs pages

**Files:** Create `web/src/pages/{Proof,Logs}.vue`, components `ProofRow.vue`, `LogView.vue`, `Transcript.vue`, `SessionStats.vue`; tests.

**Interfaces:** Consumes Task 5 `/proof`, `/log`, `/stats`, Task 6 `/sessions`, Task 7 `log` events.
- Proof: one row per check (name, milestone, pass / ratchet with metric and trend / fail, ours | reference images, when); click opens history (trend list) and a diff overlay (CSS `mix-blend-mode: difference` of the two images); unlabelled frames folded behind "show (N)".
- Logs: follow toggle, errors-only, last 1h / all; buttons copy selection, copy last 200 lines (`navigator.clipboard`, fallback select-all), download (`/log?lines=5000` as a file); session list → transcript view; Sessions averages table.

- [ ] **Step 1: Failing Vitest:** `ProofRow shows ratchet metric and trend arrow`; `unlabelled frames are folded`; `LogView renders "<script>" as text` (no element created); `copy last 200 lines writes exactly 200 lines`.
- [ ] **Step 2–4:** FAIL → implement → PASS. **Step 5:** Commit `ui: proof and logs pages`.

### Task 11: Plan, Files and Settings pages

**Files:** Create `web/src/pages/{Plan,Files,Settings}.vue`, `SteerForm.vue`; tests.

**Interfaces:** Consumes `/plan`, `/files/{key}`, existing POST `/inbox`, `/ladder`, `/start|stop|restart`, `GET /api/models`.
- Plan: items with done collapsed; tickets with state; SteerForm (kind: hint | add | skip | bug | feature | goal; urgency for tickets; id for hint/skip) posting `{kind,id,text}` exactly as today (ticket urgency goes in `id`). Form state survives live updates.
- Files: list from the allow-list, raw `<pre>` text, copy and download buttons.
- Settings: path, endpoints, rev, ladder editor (3 selects from `/api/models`), start/stop/restart with confirm. Restart lives only here and in the header.

- [ ] **Step 1: Failing Vitest:** `SteerForm keeps its text when the store updates`; `ticket kinds send urgency as id`; `admin-only controls are hidden for viewers` (role from `GET /api/whoami` → add this endpoint in `api.go` with a Go test: returns `{"role":"viewer"|"admin"}`).
- [ ] **Step 2–4:** FAIL → implement → PASS. **Step 5:** Commit `ui: plan, files and settings pages`.

### Task 12: Projects page and cutover

**Files:** Create `web/src/pages/Projects.vue`; modify `serve.go` (delete `viewOf`, `repoView`, `page`, `projectsPage`, dashboard JS/CSS; keep `/login`, `/logout`, `need`, `role`, `/evidence`), `control.go` routes unchanged; update `live_test.go` `TestDashboardShowsEvidenceLiveAndServesImages` to assert via `/api/projects/{name}` and `/evidence?p=`; `README.md` dashboard section.

**Interfaces:** Consumes `/api/projects`, controller POSTs (`POST /api/projects` create, connect, start/stop, assets) — the create wizard keeps its current fields, ported as-is.

- [ ] **Step 1: Failing tests:** Go `TestOldDashboardGone` (`GET /` serves the SPA `index.html`, body has no `repoView` markers); Vitest `Projects lists cards with state, progress and now line`, `viewer sees no Start/Stop`.
- [ ] **Step 2–4:** FAIL → implement/remove → PASS; `gofmt -l .` empty, `go vet ./...` clean.
- [ ] **Step 5:** Commit `web: projects page; remove the template dashboard`.

### Task 13: Deploy and smoke

- [ ] **Step 1:** `deploy/deploy.sh` → prints `deployed <rev>`, `/login -> 200`.
- [ ] **Step 2:** Smoke (from the laptop, viewer token): `GET /api/projects` lists qwenchip-8 and cavechip-8; open `/p/qwenchip-8/overview` in a browser: a `now` update arrives within 5 s while a session runs; restart the web service (`systemctl --user restart openloop-web`) and confirm the page reconnects by itself.
- [ ] **Step 3:** Report to the user with a screenshot of the Overview; loops are not restarted by this deploy (web only).
