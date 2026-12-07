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
3. Loop: first `- [ ]` in PLAN.md -> session -> `verify.sh`. Green: commit. Before the commit a short reviewer session reads the diff and rejects cheats (loosened tests, hardcoded outputs, unrelated edits); it is skipped when only PLAN.md/NOTES.md changed, fails open, and `OPENLOOP_REVIEW=off` disables it. Red: `git reset --hard`, note the failure in NOTES.md, retry on the next model rung; a session that blows its time, context or output budget, loops on the same tool call 4 times, or makes 50 tool calls without an edit is too big for any rung and is split at once; when every rung has failed the increment is split once (pieces start back on the first rung); a failure after that marks it `- [!]`. Editing `verify.sh` counts as a failure.
4. Plan exhausted: refine (reconsiders `- [!]` items, checks GOAL.md for real), then bug-hunt. A `DONE` file ends the run, but only if `verify.sh` passes at that moment.
5. Unattended safety: dead sessions (opencode/model down, <2 min) back off and retry without blocking the plan; increment/split/tighten sessions time out at 20 min, bootstrap/refine/bug-hunt at 60, verify at 20, killing the whole process tree. It stops on goal met, 3 idle rounds, 5 blocked increments in a row, or 12 dead sessions in a row.
6. `NOTES.md` carries lessons between sessions.
7. When the run ends normally (goal met, stuck, stalled) and `gh` is available, it opens a draft PR for the branch listing the commits and blocked items. It never merges. `OPENLOOP_PR=none` disables.

Log (`openloop.log`) is one line per event plus one summary per session: steps, tools, peak context, compactions, tok/s.

## Release

`git tag v0.1.0 && git push origin v0.1.0` -> CI builds linux/darwin amd64+arm64 and publishes a GitHub release.

## Models

`OPENLOOP_LADDER="provider/low,provider/xhigh"` sets the models tried per increment, in order (default: one model). Planning roles (bootstrap, tighten, split, refine) and bug-hunt use the last rung, or `OPENLOOP_MODEL_PLAN` if set. The top rung gets three times the session timeout. Each session log line shows the model used.
