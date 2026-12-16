#!/usr/bin/env bash
# Decide whether the nightly published-image test runs and which tag it tests.
# Usage: scripts/nightly-gate.sh --event EVENT [--days N]
#   EVENT: schedule | workflow_dispatch | workflow_run
# A scheduled run is skipped (run=false) when main has no commits and no new tags in the
# last N days (default 7); dispatch and workflow_run always run. The tag under test is the
# newest stable vX.Y.Z tag (never an rc or a module tag). Prints run=, reason=, tag= and
# appends the same lines to $GITHUB_OUTPUT when set. Env: NIGHTLY_MAIN_REF (origin/main).
set -euo pipefail

usage() {
  echo "usage: $0 --event schedule|workflow_dispatch|workflow_run [--days N]" >&2
  exit 2
}

event=""
days=7
while [ $# -gt 0 ]; do
  case "$1" in
    --event) [ $# -ge 2 ] || usage; event="$2"; shift 2 ;;
    --days) [ $# -ge 2 ] || usage; days="$2"; shift 2 ;;
    *) usage ;;
  esac
done
case "$event" in
  schedule | workflow_dispatch | workflow_run) ;;
  *) usage ;;
esac
case "$days" in
  '' | *[!0-9]*) usage ;;
esac

cd "$(git rev-parse --show-toplevel)"
main_ref="${NIGHTLY_MAIN_REF:-origin/main}"

tag=$(git tag --list 'v[0-9]*' | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | tail -n 1 || true)

has_activity() {
  local recent cutoff stamp
  recent=$(git log "$main_ref" --since="$days days ago" -1 --format=%H 2>/dev/null || true)
  [ -n "$recent" ] && return 0
  cutoff=$(($(date +%s) - days * 86400))
  while read -r stamp; do
    [ -n "$stamp" ] || continue
    [ "$stamp" -ge "$cutoff" ] && return 0
  done < <(git for-each-ref --format='%(creatordate:unix)' refs/tags)
  return 1
}

if [ -z "$tag" ]; then
  run=false
  reason="no stable tag"
elif [ "$event" = schedule ] && ! has_activity; then
  run=false
  reason="no activity in the last $days days"
else
  run=true
  reason="$event"
fi

out="run=$run
reason=$reason
tag=$tag"
echo "$out"
if [ -n "${GITHUB_OUTPUT:-}" ]; then
  echo "$out" >> "$GITHUB_OUTPUT"
fi
