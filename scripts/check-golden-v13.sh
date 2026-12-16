#!/usr/bin/env bash
# v1.3 compatibility guard (DEBT-06): the stateless goldens must be byte-identical to tag v1.3.0.
# Never skips: a missing tag is a hard failure.
set -euo pipefail

if ! git rev-parse -q --verify refs/tags/v1.3.0 >/dev/null; then
  echo "check-golden-v13: tag v1.3.0 not found; run: git fetch --tags (CI: checkout with fetch-depth: 0)" >&2
  exit 1
fi

git diff --exit-code v1.3.0 -- internal/eppsim/testdata/golden/ || {
  echo "check-golden-v13: goldens differ from v1.3.0; never regenerate them (D-10)" >&2
  exit 1
}

echo "check-golden-v13: OK"
