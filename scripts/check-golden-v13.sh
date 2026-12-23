#!/usr/bin/env bash
# v1.3 compatibility guard (DEBT-06): the stateless goldens must be byte-identical to tag v1.3.0.
# Never skips: a missing tag is a hard failure.
set -euo pipefail

if ! git rev-parse -q --verify refs/tags/v1.3.0 >/dev/null; then
  echo "check-golden-v13: tag v1.3.0 not found; run: git fetch --tags (CI: checkout with fetch-depth: 0)" >&2
  exit 1
fi

# golden-exceptions: a changed path passes only with a row whose sha256 equals the working-tree file.
exceptions_file="$(dirname "${BASH_SOURCE[0]}")/golden-exceptions.txt"
golden_excepted() {
  local path="$1" want have
  [ -f "$exceptions_file" ] && [ -f "$path" ] || return 1
  have=$(sha256sum "$path" | cut -d' ' -f1)
  want=$(awk -F'\t' -v p="$path" '$1 == p && $1 !~ /^#/ && $3 != "" {print $2}' "$exceptions_file")
  [ -n "$want" ] || return 1
  for w in $want; do [ "$w" = "$have" ] && return 0; done
  return 1
}

fail=0
while IFS= read -r f; do
  [ -n "$f" ] || continue
  if golden_excepted "$f"; then
    continue
  fi
  echo "check-golden-v13: $f differs from v1.3.0 with no hash-pinned entry in golden-exceptions.txt; never regenerate them (D-10)" >&2
  fail=1
done < <(git diff --name-only v1.3.0 -- internal/eppsim/testdata/golden/)
[ "$fail" -eq 0 ] || exit 1

echo "check-golden-v13: OK"
