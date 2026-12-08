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

Install: download a binary from Releases, or `go build -o openloop .`.

## What it does

1. Creates/switches to branch `openloop/<date>`; never touches your branch. Pushes it to `origin` after each commit (best-effort, never force; `OPENLOOP_REMOTE=<name>` to change, `none` to disable). Auto-commits skip likely secret files (`.env`, keys, `credentials*`), and failure notes are redacted.
2. Preflight bootstraps whatever is missing: `TOOLS.md` + `verify.sh` (repo investigation), `GOAL.md`, `PLAN.md`.
3. Loop: first `- [ ]` in PLAN.md -> session -> `verify.sh`. Green: commit. Before the commit a short reviewer session reads the diff and rejects cheats (loosened tests, hardcoded outputs, unrelated edits); it is skipped when only PLAN.md/NOTES.md changed, fails open, and `OPENLOOP_REVIEW=off` disables it. Red: `git reset --hard`, note the failure in NOTES.md, retry on the next model rung; a session that blows its time, context or output budget, loops on the same tool call 4 times, or makes 50 tool calls without an edit is too big for any rung and is split at once; when every rung has failed the increment is split once (pieces start back on the first rung); before an increment is finally marked `- [!]`, a long investigator session (top rung, up to 90 min, no source edits allowed) writes a hint section for it into `HINTS.md` (root cause, exact edit, verify command, pitfalls) and the increment gets one more top-rung try; `OPENLOOP_ANALYZE=off` disables. Every increment session reads `HINTS.md`, so you can write hints by hand too (a section headed with the increment id). A failure after that marks it `- [!]`. Editing `verify.sh` counts as a failure.
4. Plan exhausted: refine (reconsiders `- [!]` items, checks GOAL.md for real), then bug-hunt. A `DONE` file ends the run, but only if `verify.sh` passes at that moment.
5. Unattended safety: dead sessions (opencode/model down, <2 min) back off and retry without blocking the plan; increment/split/tighten sessions time out at 20 min, bootstrap/refine/bug-hunt at 60, verify at 20, killing the whole process tree. It stops on goal met, 3 idle rounds, 5 blocked increments in a row, or 12 dead sessions in a row.
6. `NOTES.md` carries failures and diagnoses between sessions. Once it has grown by 2 KB, a curator session (top rung, 10 min base) distills it into `LESSONS.md`, a playbook of at most 40 lines / 6 KB (where things live, commands that work, dead ends to avoid) that every increment reads first. It may touch only LESSONS.md, its output is redacted, and an oversized result is discarded. `OPENLOOP_CURATE=off` disables it.
7. When the run ends normally (goal met, stuck, stalled) and `gh` is available, it opens a draft PR for the branch listing the commits and blocked items. It never merges. `OPENLOOP_PR=none` disables.

Log (`openloop.log`) is one line per event plus one summary per session: steps, tools, peak context, compactions, tok/s.

## Release

`git tag v0.1.0 && git push origin v0.1.0` -> CI builds linux/darwin amd64+arm64 and publishes a GitHub release.

## Models

`OPENLOOP_LADDER="provider/low,provider/xhigh"` sets the models tried per increment, in order (default: one model). Planning roles (bootstrap, tighten, split, refine) and bug-hunt use the last rung, or `OPENLOOP_MODEL_PLAN` if set. The top rung gets three times the session timeout. Each session log line shows the model used.

## Running on a VM with a remote model server

The loop only needs `opencode` and a reachable OpenAI-compatible endpoint, so it can live on a small VM while a GPU box runs `llama-server`:

- On the GPU box: `llama-server --host 0.0.0.0 --api-key <key> ...`. On the VM, set the provider's `options.baseURL` in `~/.config/opencode/opencode.json` to `http://<gpu-box>:8002/v1` (and its `apiKey`).
- Before every session openloop checks `<baseURL>/models` (override with `OPENLOOP_MODEL_URL`; any HTTP answer below 500 counts as up). If the server is down it waits up to 30 min, then the session counts as a dead one and the usual backoff applies.
- Give the VM a deploy key scoped to the one repo rather than your main GitHub credentials: sessions run with `--auto`, i.e. unprompted shell access.

## Status page

```
OPENLOOP_WEB_TOKEN=secret ./openloopctl serve 0.0.0.0:8080 /path/to/repo [/path/to/other]
```

A read-only dashboard with an Overview tab (refreshes every 15 s) and a Files tab that shows the raw GOAL, PLAN, NOTES, LESSONS, HINTS, TOOLS and the full log (a fixed list of names, never a client-supplied path). With a token it shows a sign-in page first and then sets an HttpOnly, SameSite=Strict cookie (30 days; the cookie holds a hash, not the token). `?token=` and `Authorization: Bearer` still work for scripts. The dashboard has a tab per repo and shows: running or not, stat cards (green, green/hour, failed attempts, splits, blocked, aborts, compactions, plan %), the increment being worked on and the last session's stats, the goal from GOAL.md, the model ladder, plan progress (blocked, next, recently done), recent commits, and a colour-coded log.

It only shows the repos named on the command line. Without a token it only answers loopback `Host` headers and refuses to bind a non-local address. Put it behind your reverse proxy with TLS if it leaves the LAN (the cookie is marked Secure when it sees HTTPS). There are no start/stop controls on purpose.
