# 0016: Playwright for browser end-to-end tests
Status: accepted (2026-12-19, owner asked for CI E2E tests in the browser)

## Context
The Go end-to-end test covers the API flow, and the web tests cover TypeScript logic, but no test clicked through the
screens. Agents checked the UI with throwaway headless-browser scripts that were never committed.

## Decision
- Browser tests use Playwright (`@playwright/test`), pinned to one version in `e2e/package.json`, and run in the
  matching `mcr.microsoft.com/playwright` image, so no browser is installed on the host.
- They run in CI on every pull request (`browser` job) against the Docker stack with the mock AI. Runs with a real
  model stay in the manual `eval` workflow.
- Two projects: Chromium desktop and a phone (Pixel 7), because alerts are read on the phone.

## Alternatives
- Cypress: weaker multi-tab and download support, and no first-party phone emulation in the open-source runner.
- Detox or Maestro for the Expo app: needed only once native builds ship; Playwright covers Expo web.

## Consequences
- `make test-browser` needs only Docker. Locally it takes about 2 minutes, mostly the image build.
- `e2e/tests/` is append-only and `e2e/playwright.config.ts` is locked, like the other tests (`docs/specs/testing.md`).
