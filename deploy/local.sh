#!/usr/bin/env bash
# Deploy committed HEAD of this checkout on the VM itself (the dashboard Agent works in ~/OpenLoop-dev): what deploy.sh
# does over ssh, minus the frontend build, which needs docker or node the service account lacks. A web/ change since
# the deployed revision is refused here: deploy it from a workstation with deploy/deploy.sh.
set -euo pipefail
cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/.."
dir="$HOME/${OPENLOOP_DEPLOY_DIR:-OpenLoop}"
rev="$(git rev-parse --short HEAD)"
[[ -z "$(git status --porcelain)" ]] || echo "note: uncommitted changes are not deployed; shipping committed HEAD $rev"
deployed="$(cat "$dir/.deployed-rev" 2>/dev/null || true)"
if ! git diff --quiet "$deployed" HEAD -- web 2>/dev/null; then
  echo "web/ changed since the deployed revision ${deployed:-?}: deploy from a workstation with deploy/deploy.sh" >&2
  exit 1
fi
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
git archive HEAD | tar -x -C "$tmp"
echo "$rev" >"$tmp/.deployed-rev"
rsync -a --delete --exclude /openloop --exclude /.git --exclude /web/dist "$tmp"/ "$dir/"
echo "synced $rev to $dir"
cd "$dir" && ./openloopctl update "$@"
