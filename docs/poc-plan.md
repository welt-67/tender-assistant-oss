# PoC plan: Baubranche NRW

Owner decisions (2026-12-17): prepare only (no submission), Python sidecar allowed, 3-5 free pilot firms recruited via
outreach and eBay Kleinanzeigen ads (EUR 100 tokens each), construction in NRW, Brandschutz first then Hochbau,
German UI but i18n-ready from the start.
Facts below are [unverified] unless a source is linked; verify in week 1.

## Goal
3-5 NRW construction firms (Handwerk, Bauunternehmen, 3-50 staff) use the tool on real tenders and
say what they would pay. Success: each pilot gets alerts they judge relevant, and a bid-readiness checklist for at
least 2 real tenders each, with no missed deadline or mandatory document.

## Why construction fits
- Bau is ~48% of awards by count (Destatis 2024, see research/market-germany.md). Mostly below EU threshold (EUR 5.404M),
  so VOB/A Abschnitt 1 applies, not EU rules [unverified].
- Documents are standardised: Leistungsverzeichnis often GAEB X83 (XML, parseable without OCR), Eigenerklärungen,
  Formblätter (VHB-style), Referenzen, Unbedenklichkeitsbescheinigungen, Nachweise (Handwerkskammer, Versicherung) [unverified].
- NRW: vergabe.nrw.de has an open-data document (see research) and a central portal; many municipalities use it.

## Scope (in)
1. Ingest NRW + Bau notices (Datenservice/Bekanntmachungsservice eForms-DE, vergabe.nrw.de open data, TED for large ones). Normalise to own model, CPV 45xxxxxx + NUTS DEA.
2. Alerts: filter by trade (Gewerk/CPV), radius, value range; daily email digest.
3. Tender page: AI summary with source page and quote per fact: deadlines (Angebotsfrist, Bindefrist, Rückfragefrist), Eignungskriterien, Zuschlagskriterien, required forms, Ausführungsfristen, Vertragsstrafen, Gewährleistung.
4. Readiness checklist against the company's proof vault: per requirement ok / missing / expiring, with evidence link.
5. Proof vault v1: company data, certificates with expiry, references (Bauvorhaben, Auftraggeber, Summe, Zeitraum), upload + manual fields. No RAG drafting yet.
6. Prefill known forms (Eigenerklärung, Referenzliste) from vault into DOCX/PDF, human review mandatory.

## Out (for the PoC)
Submission to portals, price calculation/Kalkulation, legal advice on exclusion risk (RDG: show requirements and gaps,
no verdicts on legality), multi-user roles, billing, other regions and trades, mobile app.

## Architecture (PoC cut)
Go modular monolith + ingest worker + Docling Python sidecar (ADR needed). Postgres + pgvector, Keycloak, OTLP to LGTM,
OpenAPI, Expo web. LLM via one gateway package with EU-region provider; token usage metered per pilot from day one
(this is the future resale model). Document download: user supplies the file (upload) in the PoC; no portal login automation.

## Plan (revised: build is agent-paced, pilots are human-paced)
The earlier "6 weeks" was my default for a human team plus pilot feedback loops, not a build estimate. Agents build
continuously, so build work is measured in days and is not the bottleneck. The calendar is set by recruiting, getting
real tenders, pilot usage and feedback, and tender deadlines (a pilot only learns something when a real tender runs).
Build durations below are rough guesses, not commitments.

| Track | Work | Pace | Exit check |
|---|---|---|---|
| Human, start now | Recruit 3-5 NRW firms (Brandschutz first, then Hochbau): outreach + eBay Kleinanzeigen ad, screening call, DPA. Start with warm Brandschutz contacts. Expect resistance to AI tools: sell it as deadline/checklist safety, not "AI". | days to weeks, parallel to build | 3 firms say yes |
| Human, start now | Collect 30 real Bau/Brandschutz tenders (pilots' past bids, public notices) as golden set. | with recruiting | golden set exists |
| Agent, day 0-1 | Verify Datenservice/vergabe.nrw.de/TED licences and terms; RDG disclaimer wording; ADRs (sidecar, LLM provider, i18n). | ~1 day | sources confirmed or replaced |
| Agent, ~2-3 days | Scaffold from factory templates, Keycloak, Postgres, CI, i18n from day one (German first, message catalogs, no hardcoded strings), OTLP. | ~2-3 days | app boots, CI green |
| Agent, ~3-5 days | Ingest + normalise + CPV/NUTS alerts + digest. | ~3-5 days | alerts on live NRW notices |
| Agent, ~1 week | Document pipeline (ZIP, GAEB, XLSX, PDF), schema extraction with provenance, eval harness on golden set. | ~1 week, needs golden set | deadline + mandatory-criteria recall >= 95% |
| Agent, ~1 week | Proof vault v1, readiness checklist, expiry reminders, form prefill + export, German UI polish, per-pilot token budget. | ~1 week | checklist correct on real tenders |
| Human, after build | Pilots run real tenders; feedback calls; willingness-to-pay interviews. | 3-6 weeks, set by tender deadlines | go/no-go memo |

Realistic shape: a usable PoC build in roughly 2-3 weeks of agent work if the golden set arrives in week 1; the
pilot phase after it dominates the calendar. Human review time (PR review, your decisions) is the real build limiter.

## Token budget (EUR 100 per company)
Rough estimate, [unverified] prices: a full tender package is ~30 files, maybe 200-500 pages, ~150-400k tokens.
Section-first extraction with a cheaper model for routing and a stronger one only for deadlines and criteria, plus
caching, should land around EUR 0.3-1.50 per tender. Alerts and embeddings are negligible. So EUR 100 covers roughly
70-300 analysed tenders per company, far above what a small firm bids on in a month. Enough for the PoC; the budget
guard caps it and we measure the real cost per tender in the first run and adjust.

## Risks
- Portal documents need registration; PoC uses uploads, so friction for pilots (mitigate: onboarding by video call).
- Extraction misses a deadline: always show source quote, red banner on low confidence, never "all clear" wording.
- RDG: product states requirements and gaps, never legal assessments; get opinion before paid launch.
- eBay Kleinanzeigen ad may attract non-target users: screening call before access. Terms of the ad platform for B2B ads not checked.
- Free token cost: cap per pilot (budget guard from recipe-generator pattern, `internal/billing`).
- Pilot data is company-confidential: EU hosting, per-tenant isolation, DPA with pilots, delete on request.

## Open questions for the owner
1. (Answered) Warm contacts in the Brandschutz industry exist; use them for the first pilots.
2. (Answered) Owner reviews PRs; agents may merge low-risk changes (docs, tests, small fixes) themselves.
3. (Answered) Market it as AI-native.
