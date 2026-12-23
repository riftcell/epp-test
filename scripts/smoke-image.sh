#!/usr/bin/env bash
# Run the extended container smoke (EPP sequence, transfer, poll, admin clock)
# against any mock-servers image reference (tag or repo@sha256:... digest).
# Used by the release.yml verify job and nightly.yml; ci.yml keeps its own
# inline steps because it also runs the PHP/openssl checks.
#
# Usage: scripts/smoke-image.sh IMAGE MODE   (MODE: stateful|stateless)
set -euo pipefail

if [ "$#" -ne 2 ] || { [ "$2" != stateful ] && [ "$2" != stateless ]; }; then
  echo "usage: $0 IMAGE stateful|stateless" >&2
  exit 2
fi

IMAGE=$1
MODE=$2
TOKEN=smoke-image-token # test-only fixed token, not a secret
epp="smoke-epp-$$"
rri="smoke-rri-$$"
ok=0

cleanup() {
  if [ "$ok" -ne 1 ]; then
    docker logs "$epp" >&2 2>&1 || true
    docker logs "$rri" >&2 2>&1 || true
  fi
  docker rm -f "$epp" "$rri" >/dev/null 2>&1 || true
}
trap cleanup EXIT

cd "$(git rev-parse --show-toplevel)"

docker run -d --name "$epp" -p 7700:7700 -p 7702:7702 \
  -e EPP_MOCK_MODE="$MODE" -e EPP_MOCK_ADMIN_ADDR=0.0.0.0:7702 \
  -e EPP_MOCK_ADMIN_TOKEN="$TOKEN" "$IMAGE" >/dev/null
docker run -d --name "$rri" -p 7701:7701 --entrypoint /mock-rri-server "$IMAGE" >/dev/null

for port in 7700 7701 7702; do
  timeout 30 bash -c "until (echo > /dev/tcp/127.0.0.1/$port) 2>/dev/null; do sleep 1; done"
done

wait_healthy() {
  local name=$1
  for _ in $(seq 1 60); do
    if [ "$(docker inspect -f '{{.State.Health.Status}}' "$name" 2>/dev/null)" = healthy ]; then
      return 0
    fi
    sleep 1
  done
  echo "container $name did not become healthy:" >&2
  docker inspect -f '{{json .State.Health}}' "$name" >&2 || true
  return 1
}
wait_healthy "$epp"
wait_healthy "$rri"

banner=$(docker logs "$epp" 2>&1)
printf '%s\n' "$banner"
grep -q 'mock-epp-server listening on' <<<"$(head -1 <<<"$banner")"
grep -q "mode=$MODE" <<<"$banner"

EPP_SMOKE_MODE="$MODE" EPP_SMOKE_ADMIN_ADDR=127.0.0.1:7702 \
  EPP_SMOKE_ADMIN_TOKEN="$TOKEN" make test-smoke

ok=1
echo "smoke OK: $IMAGE ($MODE)"
