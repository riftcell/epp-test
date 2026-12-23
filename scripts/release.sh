#!/usr/bin/env bash
# Release orchestration for epp-mock. Default: preflight, push the app tag, follow the
# release.yml run. --local: full local publish (RELEASING.md order).
# Usage: scripts/release.sh [--dry-run] [--yes] [--local] VERSION
set -euo pipefail

DRY_RUN=0
LOCAL=0
ASSUME_YES=0
VERSION=""

usage() {
  echo "usage: scripts/release.sh [--dry-run] [--yes] [--local] VERSION" >&2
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
    --local) LOCAL=1 ;;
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

IMAGE=$(make -s print-image 2>/dev/null) || die "could not read IMAGE: make -s print-image failed"
[ -n "$IMAGE" ] || die "could not read IMAGE: make -s print-image printed nothing"

branch=$(git rev-parse --abbrev-ref HEAD)
[ "$branch" = "main" ] || die "must release from branch main, currently on $branch"

[ -z "$(git status --porcelain)" ] || die "working tree is not clean: commit or remove uncommitted and untracked changes"

git fetch --quiet origin || die "git fetch origin failed"
local_main=$(git rev-parse main)
remote_main=$(git rev-parse origin/main 2>/dev/null) || die "origin/main not found"
[ "$local_main" = "$remote_main" ] || die "main ($local_main) does not match origin/main ($remote_main)"

info=$(scripts/release-info.sh "$VERSION") || exit 1
info_get() { printf '%s\n' "$info" | sed -n "s/^$1=//p" | head -n 1; }
V=$(info_get version)
BASE=$(info_get base)
IS_RC=$(info_get is_rc)
MODULE=$(info_get module_version)
MOD_TAG=$(info_get module_tag)
if [ -z "$V" ] || [ -z "$BASE" ]; then die "release-info returned no version"; fi

if [ "$LOCAL" -eq 1 ] && [ "$IS_RC" = "true" ]; then
  die "--local refuses pre-release versions: use the workflow (make release VERSION=$V)"
fi

APP_TAG="v$V"
HEAD_SHA=$(git rev-parse HEAD)

# Module tag guard state (soft: a root tag not on origin yet only warns). Exit 10 means
# testcontainers/eppmock/go.mod still has a replace, so the root tag run skips the module tag.
GUARD_RC=0
scripts/eppmock-tag-guard.sh --soft >/dev/null 2>&1 || GUARD_RC=$?
if [ "$GUARD_RC" -ne 0 ] && [ "$GUARD_RC" -ne 10 ]; then
  scripts/eppmock-tag-guard.sh --soft || true
  die "eppmock tag guard failed (exit $GUARD_RC)"
fi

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
MOD_LOCAL=0
MOD_DONE=0
if [ "$LOCAL" -eq 1 ]; then
  tag_state "$MOD_TAG"
  MOD_LOCAL=$LOCAL_EXISTS
  MOD_DONE=$REMOTE_AT_HEAD

  command -v docker >/dev/null 2>&1 || die "docker not found in PATH"
  docker info >/dev/null 2>&1 || die "docker daemon not reachable"

  if [ "$DRY_RUN" -eq 0 ]; then
    if [ -z "${DOCKERHUB_USERNAME:-}" ] || [ -z "${DOCKERHUB_TOKEN:-}" ]; then
      die "--local needs DOCKERHUB_USERNAME and DOCKERHUB_TOKEN to sync the Docker Hub overview"
    fi
    docker_cfg="${DOCKER_CONFIG:-$HOME/.docker}/config.json"
    if [ -f "$docker_cfg" ] && grep -Eq 'index\.docker\.io|"credsStore"|"credHelpers"' "$docker_cfg"; then
      :
    else
      echo "warning: could not determine docker login state; push will fail if not logged in" >&2
    fi
  fi
fi

echo "Preflight OK"
echo "  version:     $V"
echo "  app tag:     $APP_TAG$([ "$APP_DONE" -eq 1 ] && echo ' (already on origin at HEAD: tag step skipped)')"
if [ "$LOCAL" -eq 1 ]; then
  if [ "$GUARD_RC" -eq 10 ]; then
    echo "  module tag:  $MOD_TAG (skipped on the root tag: replace present; tagged by the eppmock-tag workflow after the follow-up PR)"
  else
    echo "  module tag:  $MOD_TAG$([ "$MOD_DONE" -eq 1 ] && echo ' (already on origin at HEAD: step e skipped)')"
  fi
  echo "  mode:        local publish"
else
  echo "  mode:        workflow (tag push + watch)"
fi
[ "$DRY_RUN" -eq 1 ] && echo "  mode:        dry run"

# --- helpers ---------------------------------------------------------------

repo_slug() {
  local origin_url slug=""
  origin_url=$(git config --get remote.origin.url 2>/dev/null || true)
  case "$origin_url" in
    git@github.com:*) slug="${origin_url#git@github.com:}" ;;
    https://github.com/*) slug="${origin_url#https://github.com/}" ;;
  esac
  printf '%s' "${slug%.git}"
}

actions_url() {
  local slug
  slug=$(repo_slug)
  if [ -n "$slug" ]; then
    echo "https://github.com/$slug/actions/workflows/release.yml"
  else
    echo "the Actions page of your repository (release.yml)"
  fi
}

# find_run: print the id of the release.yml run for APP_TAG at HEAD_SHA (never just "the latest").
find_run() {
  local waited=0 wait_max="${RELEASE_RUN_WAIT:-60}" interval="${RELEASE_POLL_INTERVAL:-3}" id=""
  while :; do
    id=$(gh run list --workflow release.yml --branch "$APP_TAG" --event push --limit 10 \
      --json databaseId,headSha --jq ".[] | select(.headSha == \"$HEAD_SHA\") | .databaseId" 2>/dev/null | head -n 1) || id=""
    if [ -n "$id" ]; then
      echo "$id"
      return 0
    fi
    [ "$waited" -lt "$wait_max" ] || return 1
    sleep "$interval"
    waited=$((waited + interval))
  done
}

watch_run() {
  if [ "$DRY_RUN" -eq 1 ]; then
    echo "+ gh run watch (release.yml run for $APP_TAG)"
    return 0
  fi
  if ! command -v gh >/dev/null 2>&1; then
    echo "gh not found: follow the release at $(actions_url)"
    return 0
  fi
  local id=""
  id=$(find_run) || die "could not find the release.yml run for $APP_TAG; check $(actions_url)"
  if ! gh run watch "$id" --exit-status --interval 10; then
    echo "release workflow FAILED: failed jobs:"
    gh run view "$id" --json jobs --jq '.jobs[] | select(.conclusion == "failure") | .url' || true
    exit 1
  fi
}

cancel_workflow_run() {
  if [ "$DRY_RUN" -eq 1 ]; then
    echo "+ gh run cancel (release.yml run for $APP_TAG)"
    return 0
  fi
  if ! command -v gh >/dev/null 2>&1; then
    echo "gh not found: cancel the release.yml run for $APP_TAG manually at $(actions_url) before continuing, or it will race this local publish"
    return 0
  fi
  local id=""
  if id=$(find_run) && gh run cancel "$id"; then
    return 0
  fi
  echo "warning: could not cancel the release.yml run for $APP_TAG; cancel it manually at $(actions_url) or it will race this local publish" >&2
}

tag_and_push() {
  local tag="$1" msg="$2" local_exists="$3"
  if [ "$local_exists" -eq 0 ]; then
    run git tag -a "$tag" -m "$msg"
  fi
  run git push origin "$tag"
}

# --- default flow ----------------------------------------------------------

if [ "$LOCAL" -eq 0 ]; then
  step "Local checks"
  run make test
  run make lint
  run make test-compat

  step "App tag $APP_TAG"
  if [ "$APP_DONE" -eq 1 ]; then
    echo "skipped: $APP_TAG already on origin at HEAD"
  else
    confirm "Create and push tag $APP_TAG? This starts the release workflow."
    tag_and_push "$APP_TAG" "$APP_TAG" "$APP_LOCAL"
  fi

  step "Watch release workflow"
  watch_run

  if [ "$DRY_RUN" -eq 1 ]; then
    echo
    echo "dry run complete: nothing was changed"
  else
    echo "release $APP_TAG workflow finished"
  fi
  exit 0
fi

# --- local flow ------------------------------------------------------------

step "a. App tag $APP_TAG"
if [ "$APP_DONE" -eq 1 ]; then
  echo "skipped: $APP_TAG already on origin at HEAD"
else
  confirm "Create and push tag $APP_TAG?"
  tag_and_push "$APP_TAG" "$APP_TAG" "$APP_LOCAL"
  cancel_workflow_run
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
if [ "$GUARD_RC" -eq 10 ]; then
  echo "SKIPPING module tag $MOD_TAG (replace present): tag it with the eppmock-tag workflow after the follow-up PR (see RELEASING.md)"
elif [ "$MOD_DONE" -eq 1 ]; then
  echo "skipped: $MOD_TAG already on origin at HEAD"
else
  if [ "$DRY_RUN" -eq 0 ]; then
    scripts/eppmock-tag-guard.sh || die "eppmock tag guard failed"
  fi
  confirm "Create and push tag $MOD_TAG?"
  tag_and_push "$MOD_TAG" "testcontainers/eppmock v$MODULE" "$MOD_LOCAL"
fi

step "f. GitHub release"
NOTES=$(mktemp)
echo "+ scripts/release-info.sh --notes-file $NOTES $V"
if [ "$DRY_RUN" -eq 0 ]; then
  scripts/release-info.sh --notes-file "$NOTES" "$V" >/dev/null || exit 1
fi
if command -v gh >/dev/null 2>&1; then
  confirm "Create GitHub release $APP_TAG?"
  run gh release create "$APP_TAG" --title "$APP_TAG" --notes-file "$NOTES"
else
  slug=$(repo_slug)
  if [ -n "$slug" ]; then
    echo "gh not found. Create the release at: https://github.com/$slug/releases/new?tag=$APP_TAG"
  else
    echo "gh not found. Create a GitHub release for tag $APP_TAG on your hosting site."
  fi
  echo "Notes: run scripts/release-info.sh --notes-file FILE v$V (extracts the CHANGELOG section)."
fi

step "g. Docker Hub overview"
confirm "Update the Docker Hub overview for $IMAGE?"
run scripts/dockerhub-overview.sh sync --repo "$IMAGE"

if [ "$DRY_RUN" -eq 1 ]; then
  echo
  echo "dry run complete: nothing was changed"
fi
