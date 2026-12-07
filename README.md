# openloop

Generic loop driver for local agents: runs a fresh `opencode` session per small increment, verifies with the repo's own `verify.sh`, and commits only green work.

Usage: `openloop <repo-dir>` (needs `opencode` and `git` on PATH; the repo must be clean).

Install: download a binary from Releases, or `go build -o openloop .`.

## What it does

1. Creates/switches to branch `openloop/<date>`; never touches your branch. Pushes it to `origin` after each commit (best-effort, never force; `OPENLOOP_REMOTE=<name>` to change, `none` to disable). Auto-commits skip likely secret files (`.env`, keys, `credentials*`), and failure notes are redacted.
2. Preflight bootstraps whatever is missing: `TOOLS.md` + `verify.sh` (repo investigation), `GOAL.md`, `PLAN.md`.
3. Loop: first `- [ ]` in PLAN.md -> session -> `verify.sh`. Green: commit. Red: `git reset --hard`, retry with the failure output; after 2 fails the increment is split; after 3 it is marked `- [!]`.
4. Plan exhausted: refine PLAN.md from GOAL.md, then bug-hunt, up to 10 rounds.
5. `NOTES.md` carries lessons between sessions. Sessions time out at 60 min.

Log (`openloop.log`) is one line per event plus one summary per session: steps, tools, peak context, compactions, tok/s.

## Release

`git tag v0.1.0 && git push origin v0.1.0` -> CI builds linux/darwin amd64+arm64 and publishes a GitHub release.
