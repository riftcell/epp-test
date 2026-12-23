#!/usr/bin/env bash
# Release binary size budget guard. Builds mock-epp-server and mock-rri-server and
# fails when either exceeds its byte cap in the budget file.
#
# The build flags below mirror the release Dockerfile and must change together with it
# (no -trimpath, same -ldflags).
# Toolchain: GOTOOLCHAIN is pinned to the go.mod toolchain line so local Go and CI measure
# the same stdlib. The release Dockerfile uses floating golang:1.26-alpine, so measured sizes
# can drift by a Go patch release; the ~10% headroom in the budget absorbs that drift.
#
# Usage: size-check.sh [--budget FILE] [--bin-dir DIR] [--print]
set -euo pipefail

cd "${SIZE_CHECK_REPO:-$(git rev-parse --show-toplevel)}"

budget="scripts/size-budget.txt"
bin_dir=""
print_only=0
while [ $# -gt 0 ]; do
  case "$1" in
    --budget) budget="$2"; shift 2 ;;
    --bin-dir) bin_dir="$2"; shift 2 ;;
    --print) print_only=1; shift ;;
    *) echo "size-check: unknown argument $1" >&2; exit 2 ;;
  esac
done

bins=(mock-epp-server mock-rri-server)

if [ -z "$bin_dir" ]; then
  tc=$(awk '/^toolchain /{print $2}' go.mod)
  if [ -n "$tc" ]; then
    export GOTOOLCHAIN="$tc"
  fi
  bin_dir=$(mktemp -d)
  trap 'rm -rf "$bin_dir"' EXIT
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w -X main.version=dev" -o "$bin_dir/mock-epp-server" ./cmd/mock-epp-server
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o "$bin_dir/mock-rri-server" ./cmd/mock-rri-server
fi

if [ "$print_only" -eq 1 ]; then
  for b in "${bins[@]}"; do
    echo "$b=$(stat -c %s "$bin_dir/$b")"
  done
  exit 0
fi

failed=0
for b in "${bins[@]}"; do
  cap=$(awk -F= -v n="$b" '$1==n {print $2}' "$budget")
  if [ -z "$cap" ]; then
    echo "size-check: no budget for $b" >&2
    exit 2
  fi
  size=$(stat -c %s "$bin_dir/$b")
  if [ "$size" -gt "$cap" ]; then
    echo "FAIL $b: size=$size budget=$cap over by $((size - cap)) bytes" >&2
    failed=1
  else
    echo "ok   $b: size=$size budget=$cap"
  fi
done
exit "$failed"
