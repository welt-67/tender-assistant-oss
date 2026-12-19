#!/usr/bin/env bash
set -euo pipefail

min_changed_line_coverage=80
min_mutation_efficacy=80
untested_by_design=(
  'internal/api/*.gen.go'
  'cmd/*'
)

usage() {
  echo "usage: $0 go|sidecar|web|mutation [base-ref]" >&2
  exit 2
}

[ $# -ge 1 ] || usage
stack=$1
base=${2:-origin/main}
root=$(git rev-parse --show-toplevel)
cd "$root"
mkdir -p build/coverage

diff_cover() {
  local report=$1
  local cmd=(diff-cover)
  command -v diff-cover >/dev/null || cmd=(pipx run diff-cover==12.0.0)
  "${cmd[@]}" "$report" --compare-branch="$base" --fail-under="$min_changed_line_coverage" \
    --exclude "${untested_by_design[@]}" --markdown-report "build/coverage/$stack.md"
}

case "$stack" in
  go)
    go test -p 1 -count=1 -coverpkg=./... -coverprofile=build/coverage/go.out ./...
    go run github.com/boumenot/gocover-cobertura@v1.6.0 < build/coverage/go.out > build/coverage/go.xml
    diff_cover build/coverage/go.xml
    ;;
  sidecar)
    (cd sidecar && python -m pytest -q --cov=app --cov-report="xml:$root/build/coverage/sidecar.xml")
    diff_cover build/coverage/sidecar.xml
    ;;
  web)
    (cd web && mkdir -p coverage && npm run -s coverage)
    sed 's#^SF:#SF:web/#' web/coverage/lcov.info > build/coverage/web.lcov
    diff_cover build/coverage/web.lcov
    ;;
  mutation)
    packages=$(git diff --name-only --diff-filter=AMR "$base"...HEAD -- '*.go' | { grep -v '_test\.go$' || true; } |
      { grep -vE "$(printf '%s|' "${untested_by_design[@]//\*/.*}" | sed 's/|$//')" || true; } | xargs -r -n1 dirname | sort -u)
    failed=0
    for pkg in $packages; do
      rc=0
      go run github.com/go-gremlins/gremlins/cmd/gremlins@v0.9.2 unleash --diff "$base" --workers 1 \
        --timeout-coefficient 10 --threshold-efficacy "$min_mutation_efficacy" "./$pkg" || rc=$?
      case $rc in
        0 | 20) ;;
        *) failed=1 ;;
      esac
    done
    [ -n "$packages" ] || echo "no changed Go source files, nothing to mutate"
    exit $failed
    ;;
  *)
    usage
    ;;
esac
