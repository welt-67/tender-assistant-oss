#!/usr/bin/env bash
set -euo pipefail

base=${1:-origin/main}
cd "$(git rev-parse --show-toplevel)"

append_only='(_test\.go$|^sidecar/tests/|^web/test/|^e2e/tests/|/testdata/|^fixtures/)'
locked='(^\.github/|^AGENTS\.md$|^scripts/coverage-gate\.sh$|^scripts/test-guard\.sh$|^web/test/tsconfig\.json$|^sidecar/pytest\.ini$|^sidecar/pyproject\.toml$|^sidecar/conftest\.py$|^e2e/playwright\.config\.ts$)'
weakening='(t\.Skip|SkipNow|testing\.Short\(\)|\.skip\(|\.todo\(|\bskip:|\bonly:|pytest\.mark\.(skip|xfail)|pytest\.skip|//go:build)'

database_skip='t.Skip("TEST_DATABASE_URL not set")'

merge_base=$(git merge-base "$base" HEAD)
violations=()

while IFS=$'\t' read -r status path rest; do
  target=${rest:-$path}
  if [[ $path =~ $locked || $target =~ $locked ]]; then
    violations+=("$status $target: CI and test-guard configuration may only change with approval")
    continue
  fi
  [[ $path =~ $append_only || $target =~ $append_only ]] || continue
  case "$status" in
    A)
      ;;
    M)
      removed=$(git diff --numstat "$merge_base" HEAD -- "$path" | cut -f2)
      if [ "$removed" != "0" ]; then
        violations+=("M $path: $removed existing line(s) changed or removed; tests may only be added")
      fi
      ;;
    *)
      violations+=("$status $target: existing test files may not be deleted, renamed or replaced")
      continue
      ;;
  esac
  added=$(git diff -U0 "$merge_base" HEAD -- "$path" | grep -E '^\+[^+]' | grep -E "$weakening" | grep -vF "$database_skip" || true)
  if [ -n "$added" ]; then
    violations+=("$status $path: adds a skip or build constraint: ${added//$'\n'/ | }")
  fi
done < <(git diff --name-status -M "$merge_base" HEAD)

if [ ${#violations[@]} -eq 0 ]; then
  echo "test-guard: only new tests added, no existing test, fixture or CI config changed"
  exit 0
fi

echo "test-guard: this change touches existing tests or test configuration:"
printf '  %s\n' "${violations[@]}"
if [ "${TESTS_CHANGE_APPROVED:-}" = "true" ]; then
  echo "test-guard: approved by the owner (label tests-change-approved, added after the last push)"
  exit 0
fi
echo "test-guard: needs the owner's approval: a person adds the label tests-change-approved on GitHub."
exit 1
