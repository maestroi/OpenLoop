#!/usr/bin/env bash
# deploy/deploy.sh [--sync-only] [--loops] [user@host]
# Ships the committed HEAD of this repo to the VM over ssh (no GitHub access needed there) and runs `openloopctl update`
# on it. Uncommitted changes are NOT deployed. Host: argument, $OPENLOOP_DEPLOY_HOST, or a one-line .deploy-host file
# (gitignored). The VM source dir is ~/OpenLoop unless $OPENLOOP_DEPLOY_DIR (relative to the remote home) says otherwise.
#   --sync-only  copy the files, do not build/restart anything
#   --loops      also restart running loops (discards their unfinished attempt)
set -euo pipefail
cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/.."

sync_only=0; loops=""; host="${OPENLOOP_DEPLOY_HOST:-}"
for a in "$@"; do
  case "$a" in
    --sync-only) sync_only=1 ;;
    --loops) loops="--loops" ;;
    -*) echo "unknown flag $a" >&2; exit 2 ;;
    *) host="$a" ;;
  esac
done
[[ -n "$host" || ! -f .deploy-host ]] || host="$(head -1 .deploy-host)"
[[ -n "$host" ]] || { echo "usage: deploy.sh [--sync-only] [--loops] user@host   (or set OPENLOOP_DEPLOY_HOST / .deploy-host)" >&2; exit 2; }
dir="${OPENLOOP_DEPLOY_DIR:-OpenLoop}"
[[ "$dir" =~ ^[A-Za-z0-9._/-]+$ && "$dir" != /* && "$dir" != *..* ]] || { echo "bad OPENLOOP_DEPLOY_DIR" >&2; exit 2; }

rev="$(git rev-parse --short HEAD)"
[[ -z "$(git status --porcelain)" ]] || echo "note: uncommitted changes are not deployed; shipping committed HEAD $rev"
ssh -o BatchMode=yes -o ConnectTimeout=8 "$host" true 2>/dev/null || { echo "cannot ssh to $host with a key (BatchMode)" >&2; exit 1; }

tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
git archive HEAD | tar -x -C "$tmp"
echo "$rev" >"$tmp/.deployed-rev"
# build the UI here (pinned Node image, tests included) and drop it into the tree the VM will compile; no Node or Docker on the VM
rm -rf "$tmp/internal/app/web/dist"
docker build --target web --output "type=local,dest=$tmp/internal/app/web/dist" "$tmp" || { echo "frontend build failed; nothing deployed" >&2; exit 1; }
ssh -o BatchMode=yes "$host" "mkdir -p '$dir'"
# the built binary (and a git checkout, if the dir was cloned) live in the same dir on the VM; --delete must not remove them
rsync -a --delete -e "ssh -o BatchMode=yes" --exclude /openloop --exclude /.git "$tmp"/ "$host:$dir/"
echo "synced $rev to $host:$dir"
[[ "$sync_only" == 1 ]] || ssh -o BatchMode=yes "$host" "cd '$dir' && ./openloopctl update $loops"
