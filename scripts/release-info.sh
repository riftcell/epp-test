#!/usr/bin/env bash
# Single place that decides what a release tag means: stable vs rc, base version,
# module tag, and whether VERSION, ReleaseVersion and CHANGELOG agree.
# Optionally extracts the CHANGELOG section for the release.
# Usage: scripts/release-info.sh [--notes-file PATH] TAG_OR_VERSION
set -euo pipefail

usage() {
  echo "usage: scripts/release-info.sh [--notes-file PATH] TAG_OR_VERSION" >&2
  exit 2
}

die() {
  echo "release-info: error: $*" >&2
  exit 1
}

NOTES_FILE=""
ARG=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --notes-file)
      [ "$#" -ge 2 ] || usage
      NOTES_FILE="$2"
      shift 2
      ;;
    -*)
      echo "release-info: unknown flag: $1" >&2
      usage
      ;;
    *)
      [ -z "$ARG" ] || usage
      ARG="$1"
      shift
      ;;
  esac
done
[ "$#" -eq 0 ] || usage

ROOT=$(git rev-parse --show-toplevel) || die "not inside a git repository"
cd "$ROOT"

# 1. Classify the tag. Only X.Y.Z is stable; X.Y.Z-rc.N is a release candidate.
version="${ARG#v}"
re='^([0-9]+\.[0-9]+\.[0-9]+)(-rc\.([0-9]+))?$'
[[ "$version" =~ $re ]] || die "version must look like 1.2.3 or 1.2.3-rc.1 (optional leading v), got: $ARG"
base="${BASH_REMATCH[1]}"
is_rc=false
[ -z "${BASH_REMATCH[2]}" ] || is_rc=true

# 2. VERSION file.
[ -f VERSION ] || die "VERSION file missing"
version_file=$(tr -d '[:space:]' <VERSION)
[ "$version_file" = "$base" ] || die "VERSION file is $version_file, expected $base"

# 3. version.go constants.
VERSION_GO="testcontainers/eppmock/version.go"
[ -f "$VERSION_GO" ] || die "$VERSION_GO missing"
parse_const() {
  sed -n "s/^[[:space:]]*$1[[:space:]]*=[[:space:]]*\"\\([^\"]*\\)\".*/\\1/p" "$VERSION_GO" | head -n 1
}
release_const=$(parse_const ReleaseVersion)
module_version=$(parse_const ModuleVersion)
[ -n "$release_const" ] || die "could not parse ReleaseVersion from $VERSION_GO"
[ -n "$module_version" ] || die "could not parse ModuleVersion from $VERSION_GO"
[ "$release_const" = "$base" ] || die "ReleaseVersion in $VERSION_GO is $release_const, expected $base"

# 4. CHANGELOG heading.
[ -f CHANGELOG.md ] || die "CHANGELOG.md missing"
base_re=${base//./\\.}
dated_re="^## v${base_re} - [0-9]{4}-[0-9]{2}-[0-9]{2}\$"
if [ "$is_rc" = false ]; then
  grep -Eq "$dated_re" CHANGELOG.md ||
    die "CHANGELOG.md has no dated '## v$base - YYYY-MM-DD' heading (unreleased or undated)"
else
  if ! grep -Eq "$dated_re" CHANGELOG.md &&
    ! grep -Eq "^## Unreleased \\(v${base_re}\\)\$" CHANGELOG.md &&
    ! grep -Eq "^## v${base_re}( .*)?\$" CHANGELOG.md; then
    die "CHANGELOG.md has no section for v$base (expected '## Unreleased (v$base)' or '## v$base')"
  fi
fi

# 5. Notes extraction.
if [ -n "$NOTES_FILE" ]; then
  tmp=$(mktemp)
  awk -v b="$base" -v rc="$is_rc" '
    function is_heading(line,   p, rest) {
      p = "## v" b " - "
      if (substr(line, 1, length(p)) == p) {
        rest = substr(line, length(p) + 1)
        if (rest ~ /^[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]$/) return 1
      }
      if (rc != "true") return 0
      if (line == "## Unreleased (v" b ")") return 1
      if (line == "## v" b) return 1
      if (substr(line, 1, length("## v" b " ")) == "## v" b " ") return 1
      return 0
    }
    !on && is_heading($0) { on = 1; print; next }
    on && substr($0, 1, 3) == "## " { exit }
    on { print }
  ' CHANGELOG.md >"$tmp"
  if ! grep -q '[^[:space:]]' <<<"$(sed '1d' "$tmp")"; then
    rm -f "$tmp"
    die "CHANGELOG section for v$base is empty"
  fi
  cat "$tmp" >"$NOTES_FILE"
  rm -f "$tmp"
fi

# 6. Output.
out="tag=v$version
version=$version
base=$base
is_rc=$is_rc
module_version=$module_version
module_tag=testcontainers/eppmock/v$module_version"
printf '%s\n' "$out"
if [ -n "${GITHUB_OUTPUT:-}" ]; then
  printf '%s\n' "$out" >>"$GITHUB_OUTPUT"
fi
