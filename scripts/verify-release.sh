#!/usr/bin/env bash
# Independent external verification of a published release (REL-11, D-10, D-11).
# Checks Docker Hub, the Go module proxy, the GitHub release and the Docker Hub
# overview without trusting the release workflow. Runs in a clean environment:
# empty DOCKER_CONFIG (logged out), fresh Go caches, public GOPROXY.
#
# The module-proxy check also builds a consumer that imports the eppmock module
# against the published root. For v1.5.0 the full run is only expected to pass
# after the eppmock tag exists (D-05); --skip-module serves the interim
# root-only check before that tag is pushed.
#
# Usage: scripts/verify-release.sh [--skip-overview] [--skip-run] [--skip-module] [--retries N] VERSION
#   VERSION is 1.4.0 or 1.4.0-rc.1 (optional leading v).
#   Run it from a checkout of the released tag (or main after the dating PR):
#   release-info.sh needs VERSION, ReleaseVersion and CHANGELOG to match.
# Env: DOCKER, GH, GO, GIT, CURL, IMAGE, VERIFY_SLEEP (seconds between proxy retries).
set -euo pipefail

usage() {
  echo "usage: $0 [--skip-overview] [--skip-run] [--skip-module] [--retries N] VERSION" >&2
  echo "  VERSION: 1.4.0 or 1.4.0-rc.1; run from a checkout of the released tag" >&2
  exit 2
}

die() {
  echo "verify-release: error: $*" >&2
  exit 1
}

fail() {
  echo "FAIL $1: $2" >&2
  exit 1
}

pass() {
  echo "PASS $1"
}

skip_overview=0
skip_run=0
skip_module=0
retries=6
version=""
while [ $# -gt 0 ]; do
  case "$1" in
    --skip-overview)
      skip_overview=1
      shift
      ;;
    --skip-run)
      skip_run=1
      shift
      ;;
    --skip-module)
      skip_module=1
      shift
      ;;
    --retries)
      [ $# -ge 2 ] || usage
      retries=$2
      shift 2
      ;;
    -*) usage ;;
    *)
      [ -z "$version" ] || usage
      version=${1#v}
      shift
      ;;
  esac
done
[ -n "$version" ] || usage
re='^[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$'
[[ "$version" =~ $re ]] || usage
retries_re='^[0-9]+$'
[[ "$retries" =~ $retries_re ]] || usage
is_rc=false
[[ "$version" == *-rc.* ]] && is_rc=true

DOCKER=${DOCKER:-docker}
GH=${GH:-gh}
GO=${GO:-go}
GIT=${GIT:-git}
sleep_s=${VERIFY_SLEEP:-10}

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

if [ -z "${IMAGE:-}" ]; then
  IMAGE=$(make -s print-image 2>/dev/null || true)
fi
IMAGE=${IMAGE:-riftcell/epp-mock}
MODULE_PATH=github.com/riftcell/epp-test/testcontainers/eppmock

# Clean environment (D-11).
work=$(mktemp -d)
cleanup() {
  chmod -R u+w "$work" 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT
mkdir -p "$work/docker" "$work/probe"
export DOCKER_CONFIG="$work/docker"
export GOMODCACHE="$work/mod" GOPATH="$work/go"
export GOPROXY=https://proxy.golang.org GOFLAGS='' GOPRIVATE='' GONOSUMDB='' GONOPROXY='' GOINSECURE=''

echo "verify-release: version=$version rc=$is_rc image=$IMAGE"
echo "verify-release: DOCKER_CONFIG=$DOCKER_CONFIG GOMODCACHE=$GOMODCACHE GOPATH=$GOPATH GOPROXY=$GOPROXY"

# Release metadata and notes, from the checkout.
info=$(bash scripts/release-info.sh --notes-file "$work/notes.md" "v$version") || die "release-info.sh failed for v$version"
module_version=$(sed -n 's/^module_version=//p' <<<"$info")
module_tag=$(sed -n 's/^module_tag=//p' <<<"$info")
[ -n "$module_version" ] || die "release-info.sh did not report module_version"
[ -n "$module_tag" ] || module_tag="testcontainers/eppmock/v$module_version"

# 1. dockerhub-tag
digest=$("$DOCKER" buildx imagetools inspect "$IMAGE:v$version" --format '{{.Manifest.Digest}}') ||
  fail dockerhub-tag "cannot inspect $IMAGE:v$version"
[[ "$digest" == sha256:* ]] || fail dockerhub-tag "no sha256 digest for $IMAGE:v$version, got: $digest"
pass dockerhub-tag

# 2. platforms
raw=$("$DOCKER" buildx imagetools inspect --raw "$IMAGE@$digest") || fail platforms "cannot read manifest of $IMAGE@$digest"
platforms=$(jq -r '.manifests[].platform | "\(.os)/\(.architecture)"' <<<"$raw") || fail platforms "cannot parse manifest"
for p in linux/amd64 linux/arm64; do
  grep -qx "$p" <<<"$platforms" || fail platforms "manifest is missing $p"
done
pass platforms

# 3. latest-digest
latest=$("$DOCKER" buildx imagetools inspect "$IMAGE:latest" --format '{{.Manifest.Digest}}') ||
  fail latest-digest "cannot inspect $IMAGE:latest"
if [ "$is_rc" = false ]; then
  [ "$latest" = "$digest" ] || fail latest-digest "latest is $latest, expected $digest"
else
  [ "$latest" != "$digest" ] || fail latest-digest "latest equals the rc digest $digest (latest must be unchanged by rc)"
fi
pass latest-digest

# 4. image-behaviour
if [ "$skip_run" -eq 0 ]; then
  out=$("$DOCKER" run --rm "$IMAGE@$digest" --version) || fail image-behaviour "docker run failed"
  [ "$out" = "mock-epp-server $version" ] || fail image-behaviour "--version printed '$out', expected 'mock-epp-server $version'"
  pass image-behaviour
fi

# 5. module-proxy (stable) or module tag absent (rc)
if [ "$is_rc" = false ] && [ "$skip_module" -eq 1 ]; then
  echo "SKIP module-proxy"
elif [ "$is_rc" = false ]; then
  target="$MODULE_PATH@v$module_version"
  attempt=1
  last=""
  until last=$("$GO" list -m "$target" 2>&1); do
    [ "$attempt" -lt "$retries" ] || fail module-proxy "go list -m $target: $last"
    attempt=$((attempt + 1))
    sleep "$sleep_s"
  done
  (
    cd "$work/probe"
    "$GO" mod init probe >/dev/null 2>&1
    "$GO" get "$target" 2>&1
  ) >"$work/probe.log" 2>&1 || fail module-proxy "go get $target: $(cat "$work/probe.log")"
  # Prove the module builds against the published root, not just that it resolves.
  printf 'package main\n\nimport _ "%s"\n\nfunc main() {}\n' "$MODULE_PATH" >"$work/probe/main.go"
  (
    cd "$work/probe"
    "$GO" mod tidy 2>&1
    "$GO" build ./... 2>&1
  ) >"$work/build.log" 2>&1 || fail module-proxy "go build of a consumer importing $MODULE_PATH: $(cat "$work/build.log")"
  pass module-proxy
else
  tags=$("$GIT" ls-remote --tags origin "refs/tags/$module_tag") || fail module-tag-absent "git ls-remote failed"
  [ -z "$tags" ] || fail module-tag-absent "rc must not create $module_tag, found: $tags"
  pass module-tag-absent
fi

# 6. github-release
rel=$("$GH" release view "v$version" --json body,isPrerelease,tagName) || fail github-release "no GitHub release v$version"
tag_name=$(jq -r '.tagName' <<<"$rel")
[ "$tag_name" = "v$version" ] || fail github-release "tagName is $tag_name, expected v$version"
prerelease=$(jq -r '.isPrerelease' <<<"$rel")
if [ "$is_rc" = false ]; then
  [ "$prerelease" = "false" ] || fail github-release "stable release is marked prerelease"
else
  [ "$prerelease" = "true" ] || fail github-release "rc release is not marked prerelease"
fi
body=$(jq -r '.body' <<<"$rel")
want=$(cat "$work/notes.md")
[ "$(printf '%s' "$body")" = "$(printf '%s' "$want")" ] || fail github-release "release notes differ from the CHANGELOG section"
pass github-release

# 7. overview (stable only)
if [ "$is_rc" = false ] && [ "$skip_overview" -eq 0 ]; then
  bash scripts/dockerhub-overview.sh readback --strict --repo "$IMAGE" || fail overview "Docker Hub overview differs from docs/dockerhub.md"
  pass overview
fi

echo "verify-release: all checks passed for v$version"
