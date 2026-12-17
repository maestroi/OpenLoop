---
name: deploy-openloop
description: Deploy the current committed OpenLoop code to the VM that runs the loops and the web UI, or check what is running there. Use when asked to deploy, update, roll out or roll back OpenLoop on the VM, or to see the VM's loop/web status.
---

# Deploy OpenLoop to the VM

The loops and the web UI run as systemd *user* services of the `openloop` account on the VM. The host is in the gitignored
`.deploy-host` file (one line, `user@host`) or `$OPENLOOP_DEPLOY_HOST`; read it, do not hardcode it anywhere.

**On the VM itself** (the dashboard Agent, working in `~/OpenLoop-dev`): there is no ssh hop. Commit and push, then run
`deploy/local.sh` (same rsync + `openloopctl update`, minus the frontend build; it refuses a `web/` change, which needs
`deploy/deploy.sh` from a workstation). Status commands below run as they are, without `ssh "$(cat .deploy-host)"`.

## Deploy
1. `git status` and `go test ./...` must be clean/green; the script ships **committed HEAD only** and says so if the tree is dirty.
   CI should be green on the pushed commit (`gh run list --limit 1`).
2. See what would be affected first: `ssh "$(cat .deploy-host)" 'openloopctl ls'`. Running loops are not touched by a plain deploy.
3. `deploy/deploy.sh` (reads `.deploy-host`). It rsyncs HEAD to `~/OpenLoop` on the VM, then runs `openloopctl update` there:
   rebuild, atomic binary swap, refresh units, restart the web service only, and probe `/login` (must be 200).
4. Loops keep running their old binary and are listed as "still on the old binary". **Restarting a loop discards its unfinished
   attempt**, so only run `deploy/deploy.sh --loops` (or `systemctl --user restart openloop@<name>`) after the user agrees, ideally
   between increments (check the project's `openloop.log` tail first).
5. Report the deployed revision (`openloop version` on the VM prints it) and the `/login` result.

## Roll back
Check out the previous commit in a worktree and deploy from there: `git worktree add /tmp/ol-rb <rev> && (cd /tmp/ol-rb && cp ../.deploy-host . 2>/dev/null; ./deploy/deploy.sh)`.

## Rules
- Never run `sudo` on the VM. apt, ufw and `loginctl enable-linger` are the user's steps (the `openloop` account has passwordless sudo for exactly those).
- Never print or log `~/.config/openloop/web.env` (tokens), the deploy keys in `~/.config/openloop/keys/`, or `~/.config/opencode/opencode.json`.
- Do not edit repos under `~/openloop-projects/` by hand while a loop runs there; a dirty tree on an `openloop/*` branch is discarded.
- First-time provisioning (toolchains, opencode config, ufw) is documented in the README, not done by this script.
