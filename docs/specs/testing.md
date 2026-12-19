# Testing and coverage gates

Status: in force for every pull request (2026-12-19).

## What a pull request must show

| Gate | Tool | Rule | Where |
|---|---|---|---|
| Changed lines covered | `diff-cover` on Go (Cobertura), sidecar (coverage.py XML), web (Node lcov) | ≥80% of changed executable lines run by a test | `ci` workflow, steps "Changed lines are covered by tests" |
| Tests catch bugs | `gremlins` mutation testing on changed Go code, per changed package | ≥80% of injected bugs make a test fail | `ci` workflow, backend job |
| The app works in a browser | Playwright (`e2e/`), Chromium desktop + phone, mock AI | every test passes on a fresh stack | `ci` workflow, `browser` job (`make test-browser`) |
| Tests are append-only | `scripts/test-guard.sh` | new test files and pure additions pass; edits, deletions, renames, skips and CI changes need approval | `test-guard` workflow |

Thresholds live in `scripts/coverage-gate.sh`. Excluded by design: generated code (`internal/api/*.gen.go`) and
process wiring (`cmd/*`). Web coverage counts the TypeScript modules the tests load (`src/lib`, `src/i18n`,
`src/api/client.ts`); screens (`.tsx`) are covered by the headless click-through and the flow eval, not by this gate.

Run the same checks locally: `make coverage` (needs Postgres for `TEST_DATABASE_URL`, `pip install diff-cover`).

## Browser tests

`e2e/` holds Playwright tests that drive the real stack the way a firm does: inbox, open a tender, upload the
Vergabeunterlagen, read the summary with sources, step through "Prüfen", download the pre-filled DOCX forms, receive
the daily digest in Mailpit, and the inbox on a phone. They run against `compose.yaml` plus `compose.e2e.yaml` (project
`tender-e2e`, no published ports, so they do not clash with `make up`) with the mock AI, so they cost no tokens and run
on every pull request. Each run starts from an empty database and the demo seed. Select elements by visible German
text or role, as a user would. A new screen or flow adds a test here.

## Append-only tests

Agents may add test files and add lines to existing test files. Anything else on these paths needs the owner's
approval:

- `*_test.go`, `testdata/`, `sidecar/tests/`, `web/test/`, `e2e/tests/`, `fixtures/`: an existing line changed or removed, a file
  deleted or renamed, or an added line that skips (`t.Skip`, `pytest.mark.skip`, `test.skip`, `//go:build`). The
  standard `t.Skip("TEST_DATABASE_URL not set")` guard is allowed; CI always sets the database.
- `.github/`, `AGENTS.md`, `scripts/coverage-gate.sh`, `scripts/test-guard.sh`, `web/test/tsconfig.json`, `e2e/playwright.config.ts`: any change.

Approval is the label `tests-change-approved`. The workflow only counts it when a person added it (not an app or
bot), and removes it on every new push, so each new commit needs a fresh look.

## Baseline (2026-12-19, before this change)

Line coverage across all packages: Go 60.6%, sidecar 78%, web 0% (no runtime tests yet).
Mutation test efficacy (injected bugs caught) before → after this change:

| Package | Before | After |
|---|---|---|
| alerts | 70% (digest untested) | 89% |
| parser | no tests | 94% |
| similar | 50% | 95% |
| fit | 60% | 90% |
| forms | 65% | 100% |
| extract | 69% | 100% |
| scan | 58% | 100% |
| checklist | 64% | 94% |

Surviving mutants are equivalent ones (for example a `>` vs `>=` on a score that can never equal the threshold).

## Limits

- GitHub only enforces required checks with branch protection or rulesets, which a private repository needs
  GitHub Pro or Team for. Without that, a red check is a signal, not a lock; merges stay with the owner.
- Agents act under the owner's GitHub account. The label check tells apps from people by the event's
  `performed_via_github_app`; an agent driving a browser as the owner would look like the owner.
