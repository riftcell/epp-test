#!/usr/bin/env bash
# Guard for tagging the testcontainers/eppmock module. The module must build for consumers:
# no replace for the root module, and a required root version that is a released tag on origin.
# Usage: scripts/eppmock-tag-guard.sh [--soft]
# Exit: 0 ok, 10 replace for the root module still present, 1 any other failure.
# --soft: a required root tag that is not on origin yet only warns (preflight use).
set -euo pipefail

ROOT_MODULE="github.com/riftcell/epp-test"
SOFT=0

die() {
  echo "eppmock-tag-guard: $*" >&2
  exit 1
}

for arg in "$@"; do
  case "$arg" in
    --soft) SOFT=1 ;;
    *) echo "usage: scripts/eppmock-tag-guard.sh [--soft]" >&2; exit 2 ;;
  esac
done

top=$(git rev-parse --show-toplevel) || die "not inside a git repository"
gomod="$top/testcontainers/eppmock/go.mod"
[ -f "$gomod" ] || die "testcontainers/eppmock/go.mod not found"

# Prints "replace" and/or "require <version>" lines for the root module.
facts=$(awk -v root="$ROOT_MODULE" '
  {
    sub(/\/\/.*/, "")
    n = split($0, f, /[ \t]+/)
    i = 1
    while (i <= n && f[i] == "") i++
    if (i > n) next
    if (block == "") {
      kw = f[i]
      if ((kw == "replace" || kw == "require") && f[i + 1] == "(") { block = kw; next }
      if (kw == "replace" && f[i + 1] == root) print "replace"
      if (kw == "require" && f[i + 1] == root) print "require " f[i + 2]
    } else {
      if (f[i] == ")") { block = ""; next }
      if (block == "replace" && f[i] == root) print "replace"
      if (block == "require" && f[i] == root) print "require " f[i + 1]
    }
  }
' "$gomod")

if printf '%s\n' "$facts" | grep -q '^replace$'; then
  echo "eppmock-tag-guard: testcontainers/eppmock/go.mod still has a replace for $ROOT_MODULE" >&2
  exit 10
fi

ver=$(printf '%s\n' "$facts" | sed -n 's/^require //p' | head -n 1)
[ -n "$ver" ] || die "testcontainers/eppmock/go.mod has no require for $ROOT_MODULE"
case "$ver" in
  v[0-9]*.[0-9]*.[0-9]*) ;;
  *) die "required root version $ver is not a version" ;;
esac
case "$ver" in
  *-*) die "required root version $ver is a pre-release or pseudo-version: require a stable root tag" ;;
esac

remote=$(git ls-remote --tags origin "refs/tags/$ver") || die "git ls-remote origin failed"
if [ -z "$remote" ]; then
  if [ "$SOFT" -eq 1 ]; then
    echo "eppmock-tag-guard: warn: root tag $ver not on origin yet"
    exit 0
  fi
  die "root tag $ver is not on origin"
fi
echo "eppmock-tag-guard: ok (requires $ver)"
