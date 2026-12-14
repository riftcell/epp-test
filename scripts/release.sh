#!/usr/bin/env bash
# Local release orchestration for epp-mock, following RELEASING.md order.
# Usage: scripts/release.sh [--dry-run] [--yes] VERSION
set -euo pipefail

IMAGE="riftcell/epp-mock"
DRY_RUN=0
ASSUME_YES=0
VERSION=""

usage() {
  echo "usage: scripts/release.sh [--dry-run] [--yes] VERSION" >&2
  exit 2
}

die() {
  echo "release: error: $*" >&2
  exit 1
}

step() {
  echo
  echo "==> $*"
}

run() {
  echo "+ $*"
  if [ "$DRY_RUN" -eq 1 ]; then
    return 0
  fi
  "$@"
}

confirm() {
  if [ "$DRY_RUN" -eq 1 ] || [ "$ASSUME_YES" -eq 1 ]; then
    return 0
  fi
  local answer=""
  printf '%s [y/N] ' "$1"
  read -r answer || answer=""
  case "$answer" in
    y | Y | yes | YES) return 0 ;;
    *) die "aborted" ;;
  esac
}

for arg in "$@"; do
  case "$arg" in
    --dry-run) DRY_RUN=1 ;;
    --yes) ASSUME_YES=1 ;;
    -*) echo "release: unknown flag: $arg" >&2; usage ;;
    *)
      [ -z "$VERSION" ] || usage
      VERSION="$arg"
      ;;
  esac
done
[ -n "$VERSION" ] || usage

ROOT=$(git rev-parse --show-toplevel) || die "not inside a git repository"
cd "$ROOT"

# --- preflight -------------------------------------------------------------

[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "VERSION must look like 1.2.3 (no leading v), got: $VERSION"
V="$VERSION"

branch=$(git rev-parse --abbrev-ref HEAD)
[ "$branch" = "main" ] || die "must release from branch main, currently on $branch"

[ -z "$(git status --porcelain)" ] || die "working tree is not clean: commit or remove uncommitted and untracked changes"

git fetch --quiet origin || die "git fetch origin failed"
local_main=$(git rev-parse main)
remote_main=$(git rev-parse origin/main 2>/dev/null) || die "origin/main not found"
[ "$local_main" = "$remote_main" ] || die "main ($local_main) does not match origin/main ($remote_main)"

VERSION_FILE_NO_SPACE=""
[ -f VERSION ] || die "VERSION file missing"
VERSION_FILE_NO_SPACE=$(tr -d '[:space:]' <VERSION)

VERSION_GO="testcontainers/eppmock/version.go"
[ -f "$VERSION_GO" ] || die "$VERSION_GO missing"
parse_const() {
  sed -n "s/^[[:space:]]*$1[[:space:]]*=[[:space:]]*\"\\([^\"]*\\)\".*/\\1/p" "$VERSION_GO" | head -n 1
}
RELEASE_CONST=$(parse_const ReleaseVersion)
MODULE=$(parse_const ModuleVersion)
[ -n "$RELEASE_CONST" ] || die "could not parse ReleaseVersion from $VERSION_GO"
[ -n "$MODULE" ] || die "could not parse ModuleVersion from $VERSION_GO"

[ "$VERSION_FILE_NO_SPACE" = "$V" ] || die "VERSION file is $VERSION_FILE_NO_SPACE, expected $V"
[ "$RELEASE_CONST" = "$V" ] || die "ReleaseVersion in $VERSION_GO is $RELEASE_CONST, expected $V"

ver_re=${V//./\\.}
grep -Eq "^## v${ver_re} - [0-9]{4}-[0-9]{2}-[0-9]{2}\$" CHANGELOG.md ||
  die "CHANGELOG.md has no dated '## v$V - YYYY-MM-DD' heading (unreleased or missing date)"

NOTES="docs/release-notes/v$V.md"
[ -f "$NOTES" ] || die "release notes missing: $NOTES"

APP_TAG="v$V"
MOD_TAG="testcontainers/eppmock/v$MODULE"
HEAD_SHA=$(git rev-parse HEAD)

# tag_state TAG: sets LOCAL_EXISTS and REMOTE_AT_HEAD, dies if the tag is elsewhere.
tag_state() {
  local t="$1" sha="" remote_out="" peeled="" plain=""
  LOCAL_EXISTS=0
  REMOTE_AT_HEAD=0
  if sha=$(git rev-parse -q --verify "refs/tags/$t^{commit}"); then
    LOCAL_EXISTS=1
    [ "$sha" = "$HEAD_SHA" ] || die "tag $t points at $sha, not HEAD ($HEAD_SHA)"
  fi
  remote_out=$(git ls-remote --tags origin "refs/tags/$t" "refs/tags/$t^{}") || die "git ls-remote origin failed"
  peeled=$(printf '%s\n' "$remote_out" | awk -v r="refs/tags/$t^{}" '$2 == r {print $1}')
  plain=$(printf '%s\n' "$remote_out" | awk -v r="refs/tags/$t" '$2 == r {print $1}')
  sha="${peeled:-$plain}"
  if [ -n "$sha" ]; then
    [ "$sha" = "$HEAD_SHA" ] || die "remote tag $t points at $sha, not HEAD ($HEAD_SHA)"
    REMOTE_AT_HEAD=1
  fi
}

tag_state "$APP_TAG"
APP_LOCAL=$LOCAL_EXISTS
APP_DONE=$REMOTE_AT_HEAD
tag_state "$MOD_TAG"
MOD_LOCAL=$LOCAL_EXISTS
MOD_DONE=$REMOTE_AT_HEAD

command -v docker >/dev/null 2>&1 || die "docker not found in PATH"
docker info >/dev/null 2>&1 || die "docker daemon not reachable"

if [ "$DRY_RUN" -eq 0 ]; then
  docker_cfg="${DOCKER_CONFIG:-$HOME/.docker}/config.json"
  if [ -f "$docker_cfg" ] && grep -Eq 'index\.docker\.io|"credsStore"|"credHelpers"' "$docker_cfg"; then
    :
  else
    echo "warning: could not determine docker login state; push will fail if not logged in" >&2
  fi
fi

echo "Preflight OK"
echo "  version:     $V"
echo "  app tag:     $APP_TAG$([ "$APP_DONE" -eq 1 ] && echo ' (already on origin at HEAD: step a skipped)')"
echo "  module tag:  $MOD_TAG$([ "$MOD_DONE" -eq 1 ] && echo ' (already on origin at HEAD: step e skipped)')"
[ "$DRY_RUN" -eq 1 ] && echo "  mode:        dry run"

# --- steps -----------------------------------------------------------------

tag_and_push() {
  local tag="$1" msg="$2" local_exists="$3"
  if [ "$local_exists" -eq 0 ]; then
    run git tag -a "$tag" -m "$msg"
  fi
  run git push origin "$tag"
}

step "a. App tag $APP_TAG"
if [ "$APP_DONE" -eq 1 ]; then
  echo "skipped: $APP_TAG already on origin at HEAD"
else
  confirm "Create and push tag $APP_TAG?"
  tag_and_push "$APP_TAG" "$APP_TAG" "$APP_LOCAL"
fi

step "b. Build and verify image"
run make docker-release VERSION="$V"

step "c. Push image"
publish=1
if [ "$DRY_RUN" -eq 0 ] && docker manifest inspect "$IMAGE:v$V" >/dev/null 2>&1; then
  echo "$IMAGE:v$V is already published"
  if [ "$ASSUME_YES" -eq 1 ]; then
    publish=0
  else
    printf 'already published; skip push? [y/N] '
    answer=""
    read -r answer || answer=""
    case "$answer" in
      y | Y | yes | YES) publish=0 ;;
    esac
  fi
fi
if [ "$publish" -eq 1 ]; then
  confirm "Push $IMAGE:v$V and :latest?"
  run make docker-push VERSION="$V"
else
  echo "skipped: image push"
fi

step "d. Verify published image"
run docker rmi "$IMAGE:v$V"
run env -u EPPMOCK_IMAGE make test-testcontainers

step "e. Module tag $MOD_TAG"
if [ "$MOD_DONE" -eq 1 ]; then
  echo "skipped: $MOD_TAG already on origin at HEAD"
else
  confirm "Create and push tag $MOD_TAG?"
  tag_and_push "$MOD_TAG" "testcontainers/eppmock v$MODULE" "$MOD_LOCAL"
fi

step "f. GitHub release"
if command -v gh >/dev/null 2>&1; then
  confirm "Create GitHub release $APP_TAG?"
  run gh release create "$APP_TAG" --title "$APP_TAG" --notes-file "$NOTES"
else
  origin_url=$(git config --get remote.origin.url 2>/dev/null || true)
  slug=""
  case "$origin_url" in
    git@github.com:*) slug="${origin_url#git@github.com:}" ;;
    https://github.com/*) slug="${origin_url#https://github.com/}" ;;
  esac
  slug="${slug%.git}"
  if [ -n "$slug" ]; then
    echo "gh not found. Create the release at: https://github.com/$slug/releases/new?tag=$APP_TAG"
  else
    echo "gh not found. Create a GitHub release for tag $APP_TAG on your hosting site."
  fi
  echo "Use $NOTES as the release notes."
fi

step "g. Docker Hub overview"
echo "Reminder: paste docs/dockerhub.md into the Docker Hub repository overview."

if [ "$DRY_RUN" -eq 1 ]; then
  echo
  echo "dry run complete: nothing was changed"
fi
