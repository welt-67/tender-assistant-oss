# 0009: Hosted web app, installable as PWA; no full desktop app
Status: accepted (2026-12-17)

Context: pilots are small Bau/Brandschutz firms who may expect "an app" with an icon rather than a browser tab.
Architecture (docs/specs/architecture.md) already assumes a hosted service with an Expo web client; UX spec says
mobile-friendly web first because alerts are read on the phone. The PoC needs daily alerts, per-tenant token metering
and budget caps, Keycloak tenancy with row-level security, and later hosted monetization.

Options:
1. Hosted web app only (Expo web).
2. Hosted web app, installable as a PWA (manifest + icons + service worker): own window and desktop/home-screen icon
   via Chrome/Edge "Install app", Safari "Add to Dock" / "Add to Home Screen". Same code, same URL, same login.
3. Thin desktop wrapper (Electron/Tauri) loading the hosted app: real installer and taskbar icon; adds code signing
   (Windows SmartScreen, Apple notarization), auto-update channel, a second release pipeline.
4. Full desktop app with local data and logic: works offline, data stays on the PC.

Decision: optimise for PoC speed; a later rewrite of the client is acceptable. Ship option 1 (hosted Expo web app)
and add the PWA manifest/icons only when it is a cheap add-on. No wrapper or desktop app in the PoC. Revisit option 3
if pilots ask for an installed app, or when a local capability is needed (see Consequences).

Consequences:
- Alerts, metering, budget guard, LLM keys and tenancy stay server-side; nothing about billing runs on the client.
- One deploy updates every user; no installers, signing certificates or version skew during pilots.
- Phone use (alerts) is covered by the same PWA; native iOS/Android stays possible from the same Expo codebase.
- Option 4 is rejected: daily alerts need a server running when the PC is off, metering cannot be trusted client-side,
  multi-user tenancy and hosted monetization would need a sync backend anyway.
- Possible future reason for a wrapper: a user-side agent that downloads tender documents from portals with the
  user's own login (big-questions.md #2), or watched local folders. That would be a small companion, not a rewrite.
- Onboarding copy must explain "install the app" in two steps per browser.
