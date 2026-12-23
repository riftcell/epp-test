#!/usr/bin/env bash
# Docker Hub overview tool: check | sync | readback (REL-07).
#
# Usage: scripts/dockerhub-overview.sh MODE [--repo NS/NAME] [--file PATH] [--strict]
#   check     validate the paste marker and size of the overview file (offline)
#   sync      authenticate, PATCH the overview when it differs, then read it back
#   readback  compare the live overview with the file; report only (exit 0 unless --strict)
#
# Env: CURL, DOCKERHUB_API, DOCKERHUB_PATCH_URL, DOCKERHUB_USERNAME, DOCKERHUB_TOKEN, OVERVIEW_MAX_BYTES, IMAGE
#   DOCKERHUB_PATCH_URL overrides the full URL of the description PATCH (default
#   $DOCKERHUB_API/v2/repositories/NS/NAME/); use it to try the namespace form
#   /v2/namespaces/NS/repositories/NAME
set -euo pipefail

die() {
  echo "overview: error: $*" >&2
  exit 1
}

usage() {
  echo "usage: $0 check|sync|readback [--repo NS/NAME] [--file PATH] [--strict]" >&2
  exit 2
}

[ $# -ge 1 ] || usage
mode=$1
shift
case "$mode" in
  check | sync | readback) ;;
  *) usage ;;
esac

repo=""
file="docs/dockerhub.md"
strict=0
while [ $# -gt 0 ]; do
  case "$1" in
    --repo)
      [ $# -ge 2 ] || usage
      repo=$2
      shift 2
      ;;
    --file)
      [ $# -ge 2 ] || usage
      file=$2
      shift 2
      ;;
    --strict)
      strict=1
      shift
      ;;
    *) usage ;;
  esac
done

CURL=${CURL:-curl}
API=${DOCKERHUB_API:-https://hub.docker.com}
patch_url=${DOCKERHUB_PATCH_URL:-}
max=${OVERVIEW_MAX_BYTES:-24000}

if [ -z "$repo" ]; then
  repo=${IMAGE:-}
fi
if [ -z "$repo" ]; then
  repo=$(make -s print-image 2>/dev/null) || repo=""
fi
[[ "$repo" =~ ^[a-z0-9._-]+/[a-z0-9._-]+$ ]] || die "repository '$repo' is empty or not NS/NAME shaped"

[ -f "$file" ] || die "file not found: $file"

# Body preparation: marker on line 1, body after it.
if ! grep -Eq '^<!-- Paste .* -->$' <<<"$(head -n1 "$file" | tr -d '\r')"; then
  die "paste marker line missing in $file"
fi
body=$(tail -n +2 "$file" | tr -d '\r')
size=$(printf '%s' "$body" | wc -c | tr -d '[:space:]')
if [ "$size" -gt "$max" ]; then
  die "overview too large: $size bytes (max $max)"
fi

if [ "$mode" = check ]; then
  echo "overview OK: $size bytes (max $max)"
  exit 0
fi

command -v jq >/dev/null 2>&1 || die "jq is required"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
resp="$tmp/resp"
cfg="$tmp/curl.cfg"
jwt=""

# http METHOD URL [with-stdin]: prints the HTTP status; body lands in $resp.
http() {
  local method=$1 url=$2 stdin=${3:-}
  local args=(-sS -X "$method" -o "$resp" -w '%{http_code}' -H 'Content-Type: application/json')
  if [ -n "$jwt" ]; then
    args+=(--config "$cfg")
  fi
  if [ -n "$stdin" ]; then
    args+=(--data-binary @-)
    "$CURL" "${args[@]}" "$url"
  else
    "$CURL" "${args[@]}" "$url" </dev/null
  fi
}

explain() {
  local status=$1
  case "$status" in
    2??) return 0 ;;
    401) die "401 from Docker Hub: bad username or token" ;;
    403) die "403 from Docker Hub: token lacks the scope or the user is not an admin of $repo" ;;
    404) die "404 from Docker Hub: repository $repo not found or not writable by this token" ;;
    *) die "unexpected HTTP $status from Docker Hub" ;;
  esac
}

auth() {
  if [ -z "${DOCKERHUB_USERNAME:-}" ] || [ -z "${DOCKERHUB_TOKEN:-}" ]; then
    if [ "$mode" = readback ]; then
      echo "no credentials set: skipping authentication"
      return 0
    fi
    die "DOCKERHUB_USERNAME and DOCKERHUB_TOKEN must be set"
  fi
  local status
  status=$(jq -n --arg u "$DOCKERHUB_USERNAME" --arg s "$DOCKERHUB_TOKEN" '{identifier:$u,secret:$s}' |
    http POST "$API/v2/auth/token" stdin) || die "auth request failed"
  explain "$status"
  jwt=$(jq -r '.access_token // .token // empty' "$resp")
  [ -n "$jwt" ] || die "auth response contained no token"
  (
    umask 077
    printf 'header = "Authorization: Bearer %s"\n' "$jwt" >"$cfg"
  )
  chmod 600 "$cfg"
}

remote=""
fetch_remote() {
  local status
  status=$(http GET "$API/v2/repositories/$repo/") || die "GET request failed"
  explain "$status"
  remote=$(jq -r '.full_description // ""' "$resp" | tr -d '\r')
}

auth
fetch_remote

case "$mode" in
  sync)
    if [ "$remote" = "$body" ]; then
      echo "already up to date: $repo"
      exit 0
    fi
    status=$(jq -n --arg d "$body" '{full_description:$d}' |
      http PATCH "${patch_url:-$API/v2/repositories/$repo/}" stdin) || die "PATCH request failed"
    explain "$status"
    fetch_remote
    [ "$remote" = "$body" ] || die "read-back mismatch: the overview on $repo differs from $file after the write"
    echo "overview synced and read back: $repo ($size bytes)"
    ;;
  readback)
    if [ "$remote" = "$body" ]; then
      echo "overview matches $file"
      exit 0
    fi
    echo "overview differs from $file (report only)"
    if command -v diff >/dev/null 2>&1; then
      printf '%s\n' "$remote" >"$tmp/remote.txt"
      printf '%s\n' "$body" >"$tmp/local.txt"
      diff -u "$tmp/remote.txt" "$tmp/local.txt" || true
    fi
    [ "$strict" -eq 1 ] && exit 1
    exit 0
    ;;
esac
