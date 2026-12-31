# openloop

Generic loop driver for local agents: runs a fresh `opencode` session per small increment, verifies with the repo's own `verify.sh`, and commits only green work.

Run it detached with the control script:

```
./openloopctl start   <repo>   # builds the binary if missing; pid/stderr kept in <repo>/.git
./openloopctl status  <repo>   # running?, branch, this run's green/blocked/compactions, last log lines
./openloopctl logs    <repo>   # tail -f openloop.log
./openloopctl stop    <repo>   # kills the loop and its sessions; discards the unfinished attempt (openloop/* branches only)
./openloopctl restart <repo>
./openloopctl report  <repo> [all]  # throughput, green/failed per rung, why attempts failed (this run, or the whole log)
```

`openloopctl` defaults `OPENLOOP_LADDER` to `#medium,#xhigh` variants of caveling-2-mini; export your own to change it.

Usage without the script: `openloop <repo-dir>` (needs `opencode` and `git` on PATH; the repo must be clean).

Install: download a binary from Releases, or `go build -o openloop ./cmd/openloop`.

## What it does

1. Creates/switches to branch `openloop/<date>`; never touches your branch. Pushes it to `origin` between items, so only judged work is published (best-effort; only ever an `openloop/` branch; it overwrites the remote only while it still holds the commit the loop last pushed, and never pushes history that adds a likely secret file; `OPENLOOP_REMOTE=<name>` to change, `none` to disable). Auto-commits skip likely secret files (`.env`, keys, `credentials*`), and failure notes are redacted.
2. Preflight bootstraps whatever is missing: `TOOLS.md` + `verify.sh` (repo investigation), `GOAL.md`, `PLAN.md`.
3. Loop: first `- [ ]` in PLAN.md -> session -> `verify.sh`. Green: commit. Before the commit a short reviewer session reads the diff and rejects cheats (loosened tests, hardcoded outputs, unrelated edits); it is skipped when only PLAN.md/NOTES.md changed, fails open, and `OPENLOOP_REVIEW=off` disables it. Then a QA session in a fresh context does not read the diff but re-runs what the increment claims (`verify.sh`, the evidence script, any quoted command), compares real output with the claim and checks the goal was met (an "if X then Y" step whose X is false is not done); it writes `QA-PASS` (its commands and real output are appended to NOTES.md as `[qa]`) or `QA-FAIL` (the attempt is rejected); silence rejects, failed QA sessions are retried, and `OPENLOOP_QA=off` disables it. With `OPENLOOP_TDD=on` (the wizard's test-first checkbox) an increment that changes source must also add or change a test in its own file (Rust `tests/*.rs`, `*_test.go`, `test_*.py`, `*.test.ts`), and the loop re-runs those tests against the code from before the change in a throwaway worktree: they must FAIL there, otherwise the attempt is rejected (inline `#[cfg(test)]` modules cannot be separated and do not count). Test command: Cargo/go/npm autodetected, or `OPENLOOP_TDD_CMD`. Plan items tagged `[ux]` or `[devops]` (for example `- [ ] P7. [ux] run the real frontend`) run a role prompt in a fresh context: the UX tester runs the product like a user over time (start, input, wait, compare frames), may only write NOTES.md and PLAN.md, and inserts up to 3 fix increments plus a re-check when something a user would notice is wrong; DevOps owns CI, fresh-clone build, version and changelog and may not touch source, tests or verify.sh. Both go through verification. The fast path treats the UX play itself as the independent test. Fixes still get separate QA. Red: `git reset --hard`, note the failure in NOTES.md, retry on the next model rung; a session that blows its time, context (increments stop once the context passes 90k tokens, `OPENLOOP_CTX_CAP=<tokens>`, 0 = off) or output budget, loops on the same tool call 4 times, or makes 50 tool calls without an edit is too big for any rung and is split at once (when the loop itself stopped it, it first resumes that session once with no tools and asks what it found; the answer goes into NOTES.md as `[handoff]` and into the next attempt's prompt, so the retry or split builds on it instead of redoing the investigation; skipped if the session already ended above 112k, where too little of a 128k window is left; `OPENLOOP_HANDOFF=off` disables); when every rung has failed the increment is split once (pieces start back on the first rung); before an increment is finally marked `- [!]`, a long investigator session (top rung, up to 90 min, no source edits allowed) writes a hint section for it into `HINTS.md` (root cause, exact edit, verify command, pitfalls) and the increment gets one more top-rung try; `OPENLOOP_ANALYZE=off` disables. Every increment session reads `HINTS.md`, so you can write hints by hand too (a section headed with the increment id). A failure after that marks it `- [!]`. Editing `verify.sh` counts as a failure.
4. When the plan runs out, the lead reviews the goal and blocked items. A scheduled review at this point also serves as the final review. If the lead leaves no work and no accepted `DONE` claim, a bug hunt follows. A `DONE` claim still needs `verify.sh` and the acceptance checks, including those from previous goals.
5. Unattended safety: dead sessions (opencode/model down, <2 min) back off and retry without blocking the plan. Session limits (`timeoutFor` in `internal/app/main.go`): increment 60 min, fast-path solo 45, split 8, lead 12 (60 when the plan is empty), review 10, QA 10 plus twice the last verify and item-check time, investigator 30, bootstrap and bug-hunt 60; the top rung gets three times its limit except split, lead, review, QA and handoff. `verify.sh` gets 20 min and each item check 10 (`OPENLOOP_CHECK_TIMEOUT`, e.g. `30m`); a timeout kills the whole process tree. A session with no model output for 6 min is aborted. It stops on goal met, 3 idle rounds, 5 blocked increments in a row, or 12 dead sessions in a row.
6. `NOTES.md` carries failures and diagnoses between sessions. After 10,000 bytes of growth, the next builder item triggers a curator session that distills it into `LESSONS.md`, a playbook of at most 60 lines / 12 KB (where things live, commands that work, dead ends to avoid) that every increment reads first. It may touch only LESSONS.md, its output is redacted, and an oversized result is discarded. After a successful curation all but the last ~8 KB of NOTES.md (whole entries) move to `NOTES-archive.md`, so NOTES.md, which every role reads, stays small. `OPENLOOP_CURATE=off` disables it (and with it the archiving).
7. When the run ends normally (goal met, stuck, stalled) and `gh` is available, it opens a draft PR for the branch listing the commits and blocked items. It never merges. `OPENLOOP_PR=none` disables.

### Light loop for small goals

Set `OPENLOOP_LIGHT=on` for a goal one session can build. There is no plan, lead, review or QA. One session builds the whole
goal. Then come rounds: the loop runs `verify.sh`, this goal's checks and the quickest earlier ones; a fresh session uses
the product like a visitor; Claude (`OPENLOOP_MODEL_ARCHITECT`) looks at up to six of its pictures. One session gets all faults of the round
together, as symptoms only. A round that finds nothing opens the draft pull request, then every check runs once, earlier
goals' included. After a repair the next round's session tries only what was repaired, what is beside it and what the last
tester did not get to, in 15 to 45 minutes. A repair of one new fault gets no tester, only the checks, and the pull request
says so; a ticket, a fault that came back and a repair that was cut off are always tried. What a tester did not get to goes to one more short session; if that one can't try it either, the pull request
says so. It stops after 4 rounds, or when the same fault comes back twice, and the pull request says what is left.

- `OPENLOOP_LIGHT=auto` lets the architect (`OPENLOOP_MODEL_ARCHITECT`) read the goal and the code first and pick: the light
  loop, the light loop in two to four parts (one pull request), or a full plan. Without an
  answer the goal gets a full plan. It also decides once how a run that got stuck goes on: more rounds, a full plan for what
  is left, or stop. The project's page can switch a goal to a full plan, and shows each step with its faults and pictures.
- A goal of several parts is built to the end first. After every part but the last only the checks run, and what fails is
  repaired at once. After the last part one tester tries everything, in up to an hour, and one session repairs all it found.
- Every round also runs the earlier goals' quick checks, as many as fit in two minutes for each check that may run at a time.
- Before the rounds after the last part, the default branch is merged into the goal's branch. A conflict is a fault that the
  next repair solves. GitHub checks no pull request that has one.
- A check that passed in the DONE gate is not repeated until something it can see changes: any product file, or a text
  (`*.md`) or `checks/` script it uses. So a repair of one text or one check costs a few checks, not the whole round.
  `verify.sh` runs on every DONE claim.
- Before an item closes, the loop runs the short checks (up to 20 s) that speak of what the item changed, earlier goals'
  too. One that GOAL.md has made outdated is updated or retired in that item, not at the end of the goal.
- `OPENLOOP_AHEAD=1` builds the next queued goal while this one is in its DONE gate or waits for your merge, so the model
  does not stand idle. It runs as project `<name>-next` in a copy of the checkout, on top of this goal's branch, and only
  one of the two uses the model at a time. Repairs of the first are merged into the copy. When you merge the first pull
  request, the copy takes its place. Merge the pull requests in order. Building during the gate needs checks with their own
  network and `/tmp`: on Ubuntu 24.04 install `deploy/apparmor-openloop` (see the top of that file) and set
  `OPENLOOP_GATE_JOBS` to 2 or more. Without it, the next goal starts when the first waits for your merge.
- `OPENLOOP_GATE_JOBS=4` runs up to four checks at a time (those that name the same port or temp file take turns), and the
  tester then works beside them, in a clone of its own. A check that fails beside others runs again alone before it counts.
- A skipped test counts as a fault. The loop reads `--- SKIP: name` (`go test -v`), `test name ... ignored` (cargo) and
  `SKIPPED: name` (pytest `-rs`, or your own `verify.sh`) in the output of `verify.sh`; a plain `go test` hides its skips.
  Tests that are already skipped before the build stop the run, because no session can install what the machine lacks.
  That run is left out when the last goal was met on this machine and GitHub passed the code the new one starts from.
- A project with a `PLAN.md` runs the normal loop. A new ticket after the goal is met starts new rounds.
- Its sessions keep opencode's own system prompt; pushing, merging and releasing stay blocked. The build gets 90 minutes.
- An earlier check that already failed in the same way before the goal does not count against it; the pull request names it.
- `OPENLOOP_MODEL_UX` plays, or else the builder's model. Claude gets 12 calls a day here (`OPENLOOP_ARCHITECT_MAX`).

### Fast start and check reuse

Set `OPENLOOP_FAST=on` to try one builder session before planning a new goal. An existing plan keeps running. The fast plan starts with independent user testing. It requests checks for milestones in `ACCEPTANCE.md` that lack an active check for this goal, then proceeds to release prep. The builder keeps README.md, CHANGELOG.md and TRY-IT.md current as it goes; release prep checks them and proves them in a fresh clone, with review but no separate QA. Give checks unique names across goals and include the milestone tag, for example `` - **export-roundtrip** (M2): `sh checks/export.sh` ``. The tag associates a check with a milestone. The command determines whether it passes.

Within one builder attempt, the same post-change check supplies red-to-green evidence and the decision to close the item. QA and final acceptance remain separate. Release prep uses recorded examples where they still apply and proves the documented build and startup in a fresh clone.

Some release checks need the version tag that OpenLoop creates after merge. The gate can try such a check with a temporary local tag. Check history records both attempts when a retry is needed. On a new candidate the gate tries the last successful setup first for the same check name and command. A failure still triggers the other setup when available.

The worker writes structured performance events into
`.git/openloop-metrics.jsonl`. Read the report with `openloop metrics <repo>`
or the authenticated project `/metrics` API. It includes OpenCode's per-step
output and reasoning counters, tool categories, budget exits, time to the first
observed source and test edits, and cost per verified milestone across retries.
Edit token totals are sampled through the model step containing the edit.
Reasoning field coverage is tracked separately, and OpenCode may normalize
missing provider usage to zero. Shell tools have their own category.

Use `openloop record-playable <repo>` after a human play test of a clean,
committed candidate. The report keeps that elapsed time separate from final
acceptance. Keep benchmark arms in separate checkouts so each report starts
with its own first run.


## Release

`git tag v0.1.0 && git push origin v0.1.0` -> CI builds linux/darwin amd64+arm64 and publishes a GitHub release.

## Models

`OPENLOOP_LADDER="provider/low,provider/xhigh"` sets the models tried per increment, in order (default: one model). Every role except the increment builder (lead, split, bootstrap, review, QA, investigator and the rest) uses the last rung, or `OPENLOOP_MODEL_PLAN` if set (bug-hunt always uses the last rung). `OPENLOOP_MODEL_REVIEW` gives review and QA a model of their own, so another model than the builder judges the work; when its endpoint is down or its name is not in the opencode config, they use the usual one. `OPENLOOP_NO_VISION="provider/model,..."` lists models that cannot read images (put it in `common.env`): their sessions are told to judge from text. The top rung gets three times the session timeout. Each session log line shows the model used.

### A stronger model for the plan

`OPENLOOP_MODEL_ARCHITECT=claude` lets Claude Code write the plan of each goal (`ACCEPTANCE.md`, `PLAN.md`, `DIRECTION.md`, and `ARCHITECTURE.md` when there is none), once, before the local model starts building. It also looks once at the first change the lead makes to that plan, and can put it back. `claude/<model>` picks a model, and any opencode model (`provider/name`) works too. Set it per project, or in `common.env` for all of them; unset, the local model plans.

- It needs Claude Code signed in for the loop's user and draws on that subscription, about two calls per goal. `OPENLOOP_ARCHITECT_MAX` (default 4) limits the calls per project per day. The log shows the tokens of each call.
- Not signed in, over a limit or without a usable plan: the log says so and the local model plans, so the loop never waits for it.
- Claude gets no shell. It reads the project folder and can write only the plan files that are missing, so a queued goal that brings its own `PLAN.md` keeps it. With `OPENLOOP_FAST=on` the architect is not used.

## Running on a VM with a remote model server

The loop only needs `opencode` and a reachable OpenAI-compatible endpoint, so it can live on a small VM while a GPU box runs `llama-server`:

- On the GPU box: `llama-server --host 0.0.0.0 --api-key <key> ...`. On the VM, set the provider's `options.baseURL` in `~/.config/opencode/opencode.json` to `http://<gpu-box>:8002/v1` (and its `apiKey`).
- Before every session openloop checks `<baseURL>/models` (override with `OPENLOOP_MODEL_URL`; any HTTP answer below 500 counts as up). If the server is down it waits up to 30 min, then the session counts as a dead one and the usual backoff applies.
- Sessions run as opencode agent `openloop` (passed in `OPENCODE_CONFIG_CONTENT`): a short unattended-loop system prompt instead of opencode's generic one (the light loop keeps opencode's), without the question/subagent/skill/Code Mode tools (~6.5k tokens of fixed prompt down to ~2.2k). `OPENLOOP_AGENT=off` runs the default agent, for an A/B baseline. Plugins in the opencode config still add their own prompts, so keep coding-style plugins out of the loop user's config: they compete with GOAL.md and LESSONS.md.
- Give the VM a deploy key scoped to the one repo rather than your main GitHub credentials: sessions run with `--auto`, i.e. unprompted shell access.

## Status page

```
OPENLOOP_WEB_TOKEN=secret ./openloopctl serve 127.0.0.1:8080 /path/to/repo [/path/to/other]
```

A read-only dashboard (a Vue app embedded in the binary, updating live over server-sent events, no page reloads). Per project: **Overview** (state, progress and milestone chips, what the loop is doing now, plan, the proof for the current milestone, timeline, live log), **Proof** (one row per check with our frame next to the reference, metric trend and a diff overlay), **Logs** (raw log with follow, errors only, copy and download; session transcripts and per-role averages), **Plan** (plan and tickets), **Files** (the fixed allow-list: GOAL, ACCEPTANCE, PLAN, NOTES, LESSONS, DIRECTION, HINTS, TOOLS, CHECKS, REFERENCES, TICKETS and the log, raw, never a client-supplied path) and **Settings**. `/projects` lists every project. The same data is available as JSON under `/api/projects/<name>/...`. With a token it shows a sign-in page first and then sets an HttpOnly, SameSite=Strict cookie (30 days; the cookie holds a hash, not the token). Scripts send `Authorization: Bearer <token>`; a token in a URL is not accepted. Old `/?r=<n>` links redirect to `/p/<name>/overview`; projects are addressed by name (a repeated directory name becomes `-2`, `-3`).

It only shows the repos named on the command line. Without a token it only answers loopback `Host` headers and refuses to bind a non-local address. Put it behind your reverse proxy with TLS if it leaves the LAN (the cookie is marked Secure when it sees HTTPS). This mode has no start/stop controls on purpose.

## Building the dashboard UI

The dashboard is a Vue app in `internal/app/web/`, embedded in the binary from `internal/app/web/dist`. A committed placeholder `internal/app/web/dist/index.html` keeps plain `go build ./cmd/openloop` and `go test ./...` working without Node. The real build runs in Docker (pinned base images, no Node on the VM): `docker build --target web .` runs the frontend tests and build, `docker build .` produces the binary with the UI inside. `deploy/deploy.sh` runs the frontend stage on your machine and ships the result with the source; release CI does the same with `npm ci && npm run build`.

## Running as services on a VM (several projects, controlled from the web UI)

```
git clone <this repo> && cd OpenLoop
./openloopctl install        # builds + installs ~/.local/bin/openloop, systemd --user units, web tokens in ~/.config/openloop/web.env (mode 600), enables linger
./openloopctl add <name> <repo-dir> [ladder]   # register an existing checkout; starts openloop@<name>
./openloopctl ls | rm <name>
```

- **One unit per project:** `openloop@<name>.service` reads `~/.config/openloop/projects/<name>.env` (`REPO=`, `OPENLOOP_LADDER=`, `GIT_SSH_COMMAND=`, any `OPENLOOP_*`). Exit 0 (goal met, stuck, stalled) stays stopped; exit 1 (gave up on dead sessions) is retried after 10 min. Stopping kills opencode and everything it spawned (cgroup).
- **Crash recovery:** a loop that dies mid-attempt (power loss, `systemctl stop`) leaves a marker in `.git`. The next start sees it and discards the dirty tree (listing the files), on `openloop/*` branches only. A dirty tree with no marker is someone's own work and is refused.
- **Toolchains:** install what `verify.sh` needs (Go, Rust, Node, ...) for the service user, plus `opencode` with its config (provider `baseURL` pointing at the GPU boxes). The unit's PATH covers `~/.local/bin`, `~/.cargo/bin`, `~/go/bin`, `/usr/local/go/bin`; add more in a project's env file with `PATH=`.

### Web controls

`openloop-web.service` serves every registered project. With `OPENLOOP_ADMIN_TOKEN` set (>=16 chars, in `web.env`) the Projects page can **create** a project, **connect** it, **start/stop** its loop and set its model ladder. The read-only `OPENLOOP_WEB_TOKEN` can only look. Admin works only via the sign-in cookie or a Bearer header, never in a URL.

- **New project:** name, a brief (becomes `GOAL.md`; preflight then writes `TOOLS.md`, `verify.sh`, `PLAN.md`), an optional `git@github.com:owner/repo.git` and a ladder. With a remote, openloop generates an ed25519 **deploy key for that project only** (`~/.config/openloop/keys/<name>`, mode 600, `IdentitiesOnly`) and shows the public key: create the (empty) repo on GitHub yourself, add the key with write access, press **Connect**. Connect clones the repo, or inits it if it is empty, and commits the brief. No GitHub token with account-wide rights is ever on the box.
- **Endpoints:** each provider a project uses (its ladder and its plan, review and ux models) is an inference endpoint, and by default only one loop may use it at a time (`OPENLOOP_SLOTS=provider=N,...` raises that). Loops can share a one-slot `llama-server`: requests take turns, and its prompt cache in RAM (`--cache-ram`) keeps the waiting conversations; more slots (`-np`) split its context. A start that would exceed the limit is refused and names the project holding the slot.
- **What it can and can't do:** names must match `[a-z0-9-]{1,40}`; remotes must be `git@github.com:owner/repo`; projects live under `OPENLOOP_PROJECTS_ROOT` (default `~/openloop-projects`); the only process control is `systemctl --user start|stop openloop@<name>`; no delete, no arbitrary commands, no client-supplied paths. Writes need the admin role, POST, the `X-OpenLoop: 1` header and a matching `Origin` (this host, `X-Forwarded-Host`, or `OPENLOOP_WEB_ORIGINS`), are rate-limited to 60/min, and every action is appended to `~/.config/openloop/audit.log`.
- **Exposure:** the agent runs with `--auto` (a shell), so anyone with the admin token effectively has a shell as the service user. A new install listens on `127.0.0.1:8080` (`OPENLOOP_WEB_ADDR` in `web.env`). For a proxy on another machine set `0.0.0.0:8080` and restrict the port with the firewall, e.g. `sudo ufw allow from <proxy-ip> to any port 8080 proto tcp`, and terminate TLS at the proxy (it should pass `Host` and `X-Forwarded-Proto`); direct plain-HTTP access sends the tokens in cleartext. Use a VM with no other credentials on it.

### Dashboard extras

- **Live card** (while a session runs): role, model, elapsed, steps, tools, context size and the last tool calls (the driver writes `.git/openloop-live.json`).
- **Evidence:** whatever a repo's verify/evidence script writes into `.git/openloop-evidence/` (`*.png`, `*.ppm`, `*.txt`) is shown on the Overview and Proof pages, PPM converted to PNG. Name the files after the check that produced them (`<check>.png`, `<check>.ref.png` for the reference, `<check>.txt`) so Proof can pair them; other files appear as unlabelled frames. Names are whitelisted. This is how you see that something works rather than being told it does.
- **Endpoints:** up/down per provider in the project's ladder, and the deployed openloop revision.
- **Faults that are not the goal's:** before the first session on a filed `fix:` item, a short `fault` session looks for the fault in the version before the goal (a checkout of the default branch). Was it there and the goal does not ask for the repair, or two sessions could not repair it, the item moves from `PLAN.md` to `LATER.md` and the goal goes on. A ticket from a person is never set aside.
- **Steer (admin):** queue a hint (`HINTS.md` section), add an increment at the top of the plan, or block one. Plan-only; tickets have their own panel. **Tickets (bug, feature, goal change; urgency low / normal / urgent):** filed from the Overview/Plan tickets panel as `- [ ] T<n>` in `TICKETS.md`, never straight into the plan. `DONE` is removed and the lead runs before the next increment: it places 1-3 increments where the ticket fits (urgent above all open work, normal by dependency, low after the current milestone; a bug starts with a check that reproduces it), marks it `- [~]` with plan ids, and closes it `- [x]` once those are done and its check passes. From the same panel you can queue a note, bump urgency, or mark `wontfix` on an open/planned ticket. Overview shows open/planned tickets (expand for full text); Plan shows the full history. A run cannot end with open tickets. A stopped or finished project is started for a new ticket. The UI only writes to `.git/openloop-inbox/`; the loop applies and commits it before its next increment, never mid-attempt. **Restart loop** asks first, because it discards the unfinished attempt.
- **Claude operator (admin):** project **Operator** tab that runs your Claude subscription via `claude -p` (not the loop agent). Uses the service user's existing Claude Code login (`~/.claude`), or optionally `~/.config/openloop/claude.token` from `claude setup-token`. The CLI should be on PATH or at `~/.local/bin/claude`. Read-only tools only; answers land under `.git/openloop-operator/` and, when the tree is clean, a row in `INTERVENTIONS.md`. Daily budget: `OPENLOOP_OPERATOR_MAX` (default 10). Override the binary with `OPENLOOP_OPERATOR_CMD`. Starters: why stuck, help set up (brief/acceptance/MVP), harness ideas; optional handoff as an inbox hint or goal ticket.
- **Notifications:** set `OPENLOOP_NOTIFY_URL` (a Discord webhook, or an ntfy topic URL) in `~/.config/openloop/common.env` (mode 600). It posts when an increment is blocked or fails 3+ times, when a run ends (goal met, stuck, stalled, gave up) and when `DONE` is claimed falsely. Text is redacted and best-effort.

### Setting up a project from the UI (no SSH)

Projects page -> **New project**: name, brief, optional repo, models. Models come from a pick list built from the VM's opencode config (names only; the server rejects anything not in it). With a repo (`git@github.com:you/repo.git`, created empty on GitHub first) the page shows a deploy key and the steps: open the repo's deploy-keys page (link provided), paste the key, tick *Allow write access*, press **Connect**, then **Start**. Per project, *Models, ROMs and other files* lets you change the models and upload ROMs (`gb gbc nes sms gg md sfc rom bin zip`, 16 MB each) into `roms/`, which is excluded from git locally. The *evidence rule* checkbox (on by default) appends the proof-of-work requirement to the brief.

### Operator conversations

**Chat** (the rail's **Workspace chat**, and each project's **Chat** tab; admins only) runs continuing agent sessions on the VM: what a terminal Claude Code session on a workstation was. Each chat is one session that resumes on every message; the left list keeps them, per workspace and per project. A session works in an OpenLoop checkout (`~/OpenLoop-dev`, or `OPENLOOP_PILOT_DIR`; create it with `git clone https://github.com/maestroi/OpenLoop ~/OpenLoop-dev`), with the service account's skills, plugins and the read-only `openloop mcp --workspace` tools. **Claude** runs Claude Code in auto mode: its classifier lets ordinary work run and denies risky calls, which come back with an **Allow** button that resumes the session with that exact command allowed. Shell commands naming `web.env` or the deploy keys are always denied. A project chat can instead run on the project's **Local** model (the first rung of its ladder, through opencode, with tools and no approvals). **Codex**, when its CLI is logged in, stays a one-shot advisor whose chats live in the browser tab. Each turn runs in its own systemd scope, so closing the page or a deploy that restarts the web service does not stop it; **Stop** does. A session deploys from the VM with `deploy/local.sh`, which ships committed HEAD and rebuilds the frontend with the account's npm when `web/` changed.

#### One-shot advisor (Codex)

The paragraphs below describe the one-shot advisor, not the continuing Claude/Local sessions above: those have no daily allowance or project lock, run with tools in the checkout, and last until stopped.

Open a project's **Chat** tab as an administrator. Switch between Codex and Claude Code between turns. The selected provider receives recent context, including replies from the previous provider. The web service account needs the corresponding CLI on PATH and its own login. The settings indicators detect local credential files, which can expire. Use this on a trusted personal installation. All administrators share the service account's provider access. Check provider terms and usage limits before enabling access for others.

Each question sends a redacted project snapshot, question and up to four truncated prior exchanges to the selected provider. Review what the project logs contain before use. Redaction is best effort. Benchmark mode additionally sends the most recent 20 service-wide Sokoban results. Development mode produces suggestions and agent briefs based on project evidence. The chat has no source editing, experiment launch or worker control tools. Replies arrive when the CLI finishes. Threads live in session storage for this tab and project. Delete them before leaving a shared browser.

Chat shares the existing per-project operator lock and OPENLOOP_OPERATOR_MAX daily allowance. Failed CLI invocations count too. The separate legacy Claude inbox page retains the previous intervention workflow, which can commit notes.

The service reads the top-level model and effort settings from the service user's Codex config.toml and Claude Code settings.json. Transient selections in another CLI session do not transfer. The CLI default applies when a setting is absent. Chat shows per-reply input (including cached tokens), cached input and output counts separately from the OpenLoop daily cap. Codex subscription windows use the app server account API with a 30-second cache. Claude shows the last windows reported during chat, held in memory until the service restarts. Windows expire at reset. Switching providers is manual.

Project chat makes the six read-only project MCP tools available to the selected CLI. That provider can request more evidence, including screenshots and session transcripts. Workspace planning chat has no MCP access.

To explore the UI without a backend, run `cd internal/app/web && npm ci && npm run dev -- --config vite.demo.ts --host 127.0.0.1 --port 5187` and open `/p/sokoban/operator`. This preview uses synthetic data and simulated replies.

**Workspace chat** at `/operator` is available before creating a project. It has a separate daily allowance and receives no project snapshot. Type `/` to see commands.

- `/project <idea>` starts planning. Use **Use goal in new project** on a draft to edit it in the setup form. Only **Create project** submits that form.
- `/goal` or `/refine-goal` applies the embedded refine-goal guide. The operator cannot browse, so supply references and review assumptions. A draft does not replace a running project's GOAL.md.
- `/ticket <description>` opens an editable ticket. Choose a target in Workspace chat. The inbox receives it only after **File ticket**, which can also start a stopped worker. Benchmark chat excludes ticket actions.

### MCP for external clients

Run the binary over stdio under the account managing the projects. Configure the client with the absolute binary path and one of these argument lists.

| Arguments | Available tools |
| --- | --- |
| `mcp PROJECT` | `project_snapshot`, `project_proof`, `read_evidence`, `read_project_file`, `list_sessions`, `read_transcript` for one configured project |
| `mcp --workspace` | The same tools with a project argument plus `list_projects` and `compare_benchmarks` across the service |
| `mcp PROJECT --manage` | Project reads plus `file_ticket`, `queue_instruction`, `queue_goal`, `start_worker`, `stop_worker`, `restart_worker` |
| `mcp --workspace --manage` | All of the above plus `create_project` for local stopped projects |

Only enable management in trusted clients with human approval for writes. The required `confirm` argument must equal the project name. This catches target mistakes but cannot establish human consent. Treat tool output as untrusted evidence. MCP tickets and instructions enqueue without waking a stopped worker. Queued goals require a GitHub remote and follow the existing merge checks. Stop and restart can discard unfinished work.
