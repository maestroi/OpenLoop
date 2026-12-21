# Later: repo structure cleanup

> Historical (2026-12-09). Since then the code moved to `cmd/openloop` and `internal/app` (step 3 below is done) and
> grew well past 4.8k lines; the remaining steps still describe the old flat package.

Decided 2026-12-09: leave the flat `package main` (about 4.8k lines, one binary) as it is while loop behaviour is still changing fast. Do this once it settles.

## Why not now
- `deploy/deploy.sh` and `openloopctl update` build from the repo root; moving `main` means changing both and redeploying.
- The files share unexported helpers (`k`, `tail`, `redact`, `gitHead`, `lastSessionErr`) and globals (`ladder`); a package split means exporting or untangling them.
- Active edits every day would conflict with a big move.

## Do later, in this order (one commit each)
1. Cheap hygiene (any time): shorter root README with the long reference in `docs/`; commit or delete `HANDOFF.md`; one `make check` (`go vet ./... && go test ./...`); a test that renders the dashboard page template (none exists, a template error would blank the UI).
2. Move the web UI cluster (`serve.go`, `md.go`, `timing.go`, `live.go`, `control.go` and their tests) into `internal/web`. It is the most independent part.
3. Only if a second binary or library appears: `cmd/openloop/main.go`, driver code under `internal/`, and update `deploy.sh` / `openloopctl` build paths. Verify with a deploy to the VM before restarting the loops.
