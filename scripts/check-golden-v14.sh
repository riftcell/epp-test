#!/usr/bin/env bash
# v1.4 compatibility guard (DEBT-10/11/12). Never skips, never regenerates.
# Part A: goldens that existed at tag v1.4.0 must be byte-identical to the tag.
# Part B: every v1.4.0-named golden added later must be unchanged since the commit that first added it.
# Part C: no v1.4.0-named golden ever added may have been deleted.
set -euo pipefail

cd "${GUARD_REPO:-$(git rev-parse --show-toplevel)}"

if ! git rev-parse -q --verify refs/tags/v1.4.0 >/dev/null; then
  echo "check-golden-v14: tag v1.4.0 not found; run: git fetch --tags (CI: checkout with fetch-depth: 0)" >&2
  exit 1
fi

# Part A: files existing at the tag.
part_a=()
for p in internal/eppsim/testdata/golden/ \
  internal/eppsim/testdata/compat/v1.3.0-stateful-generic.golden \
  internal/eppsim/testdata/compat/v1.3.0-stateful-nicat.golden \
  internal/eppsim/testdata/compat/v1.3.0-stateful-internetx.golden \
  internal/eppsim/testdata/compat/v1.3.0-stateful-eurid.golden; do
  if git cat-file -e "v1.4.0:$p" 2>/dev/null; then
    part_a+=("$p")
  fi
done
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

if [ "${#part_a[@]}" -gt 0 ]; then
  fail_a=0
  while IFS= read -r f; do
    [ -n "$f" ] || continue
    if golden_excepted "$f"; then
      continue
    fi
    echo "check-golden-v14: $f differs from v1.4.0 with no hash-pinned entry in golden-exceptions.txt; never regenerate them (v1.4 D-07)" >&2
    fail_a=1
  done < <(git diff --name-only v1.4.0 -- "${part_a[@]}")
  [ "$fail_a" -eq 0 ] || exit 1
fi

specs=(':(glob)**/testdata/compat/v1.4.0*' ':(glob)**/testdata/compat/v1.4.0*/**')

# Part B: anchored to each file's first-add commit.
files=$(git ls-files -- "${specs[@]}")
if [ -z "$files" ]; then
  echo "check-golden-v14: no v1.4.0 goldens found" >&2
  exit 1
fi

fail=0
count=0
while IFS= read -r f; do
  [ -n "$f" ] || continue
  count=$((count + 1))
  first=$(git log --diff-filter=A --format=%H -1 -- "$f")
  if [ -z "$first" ]; then
    echo "check-golden-v14: no add commit for $f" >&2
    fail=1
    continue
  fi
  if ! git diff --quiet "$first" -- "$f" && ! golden_excepted "$f"; then
    echo "check-golden-v14: $f changed after its first commit $first; never regenerate (v1.4 D-07)" >&2
    fail=1
  fi
done <<<"$files"

# Part C: deletions.
added=$(git log --diff-filter=A --name-only --format= -- "${specs[@]}" | sort -u)
while IFS= read -r f; do
  [ -n "$f" ] || continue
  if ! git ls-files --error-unmatch -- "$f" >/dev/null 2>&1; then
    echo "check-golden-v14: $f was added in history but is now missing (deleted golden)" >&2
    fail=1
  fi
done <<<"$added"

if [ "$fail" -ne 0 ]; then
  exit 1
fi

echo "check-golden-v14: OK ($count files)"
