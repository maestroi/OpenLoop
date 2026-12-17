#!/usr/bin/env bash
# Deploy committed HEAD of this checkout on the VM itself (the dashboard Agent works in ~/OpenLoop-dev): what deploy.sh
# does over ssh. The frontend is rebuilt with the account's npm only when internal/app/web/ changed since the deployed revision;
# without npm such a change is refused: deploy it from a workstation with deploy/deploy.sh.
set -euo pipefail
cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/.."
dir="$HOME/${OPENLOOP_DEPLOY_DIR:-OpenLoop}"
rev="$(git rev-parse --short HEAD)"
[[ -z "$(git status --porcelain)" ]] || echo "note: uncommitted changes are not deployed; shipping committed HEAD $rev"
deployed="$(cat "$dir/.deployed-rev" 2>/dev/null || true)"
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
git archive HEAD | tar -x -C "$tmp"
echo "$rev" >"$tmp/.deployed-rev"
keep=(--exclude /internal/app/web/dist)
if ! git diff --quiet "$deployed" HEAD -- internal/app/web 2>/dev/null; then
  # the frontend changed: build it as the Dockerfile's web stage does (test, then build), with the account's node
  command -v npm >/dev/null || { echo "internal/app/web/ changed since ${deployed:-?} and there is no npm here: deploy from a workstation with deploy/deploy.sh" >&2; exit 1; }
  (cd "$tmp/internal/app/web" && npm ci --no-audit --no-fund >/dev/null && npm test && npm run build) || { echo "frontend build failed; nothing deployed" >&2; exit 1; }
  keep=()
fi
rsync -a --delete --exclude /openloop --exclude /.git "${keep[@]}" "$tmp"/ "$dir/"
echo "synced $rev to $dir"
cd "$dir" && ./openloopctl update "$@"
