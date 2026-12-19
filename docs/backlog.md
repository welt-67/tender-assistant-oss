---
name: PoC backlog
description: What is left until the PoC is functionally complete, prioritised; read before picking up PoC work
---
# PoC backlog (to functional completeness)

As of 2026-12-17, after the first end-to-end PoC (PRs #3, #4, #7). Owner reviews this file; agents update the status
column when they start or finish an item. Plan and scope: `docs/poc-plan.md`. Specs: `docs/specs/`.

## Definition of "functionally complete"
A pilot firm in NRW can do all of this on a hosted instance, on **real** notices and documents, without an agent
helping in the background:

1. Log in, set up its profile (trades/CPV, region, value range, email).
2. Receive a daily email with relevant new NRW Bau/Brandschutz tenders.
3. Upload the Vergabeunterlagen and get a summary where every fact has a source page and quote.
4. Deadlines and mandatory criteria are found with **≥95% recall on the 30-tender golden set**.
5. See a readiness checklist against its document library (certificates, references, past bids).
6. Export prefilled Eigenerklärung and Referenzliste for review.
7. Get reminders before deadlines and before certificates expire.
8. Stay within its EUR 100 token budget, and see how much is used.

Everything marked **P0** below is needed for that. **P1** makes pilots noticeably better and should land before or
during the pilot phase. **P2** is after the PoC.

Status: `done`, `in progress` (thread running), `todo`, `blocked` (reason given), `decision` (owner must decide).

## Already in place (PoC on main)
Go monolith (api + worker), Postgres with RLS, Python parser sidecar (pypdf/docx), Expo web UI in German with i18n,
Keycloak login (`make up-auth`), fixture ingest + CPV/keyword alerts + daily digest via Mailpit, document upload
incl. ZIP, mock LLM extraction with page + quote, fact confirmation, readiness checklist (ok/missing/expiring/unclear),
vault (company, certificates, references), DOCX export of Eigenerklärung + Referenzliste, per-tenant token metering
with a hard budget guard, OTLP telemetry, CI.

## 1. Real data in (ingestion)
| # | Item | Prio | Status | Acceptance |
|---|---|---|---|---|
| 1.1 | vergabe.NRW open-data adapter (licence checked, normalised to `Notice`, CPV 45* + Brandschutz CPVs, NUTS DEA) | P0 | in progress | Worker pulls live notices daily; licence and terms recorded in ADR 0008 |
| 1.2 | Scheduled ingest in the worker (no manual `/admin/ingest`), retries, source health metric | P0 | todo | Runs unattended for 7 days; failed runs alert |
| 1.3 | Notice versions: changed deadline or Bekanntmachung creates a new version and re-alerts saved tenders | P0 | todo | Changing a fixture deadline shows a "changed" badge and triggers a reminder |
| 1.4 | Dedup across sources (buyer, title similarity, deadline) | P1 | todo | Same tender from two sources shows once |
| 1.5 | TED adapter for above-threshold NRW Bau notices | P1 | todo | TED notices for NUTS DEA appear next to NRW ones |
| 1.6 | Datenservice öffentlicher Einkauf / Bekanntmachungsservice adapter | P2 | todo | Licence check first |
| 1.7 | Raw payload kept immutable (S3-compatible EU storage) | P1 | todo | Every notice links to its raw payload |
| 1.8 | Fetch Vergabeunterlagen automatically when a firm saves an NRW tender: anonymous ZIP from `<marketplace>/VMPSatellite/notice/<id>/documents`, unpack by portal folder (`vom_unternehmen_auszufuellende_dokumente` = forms), store per tenant only, polite rate, link to the original; failed fetch shows "Unterlagen nur nach Registrierung" + portal link. Updates ADR 0008. See `docs/research/nrw-documents.md` | P0 | decision (owner + legal: VMP NRW terms §5 X) | Saving a live NRW tender shows its documents and summary without an upload; tested on all 6 marketplaces |

## 2. Alerts and notifications
| # | Item | Prio | Status | Acceptance |
|---|---|---|---|---|
| 2.1 | Production email provider + sender domain (SPF, DKIM, DMARC), EU-hosted | P0 | decision | Owner picks provider; digest lands in Gmail/Outlook inbox, not spam |
| 2.2 | Matching tuned on real notices (CPV + keywords for Brandschutz and Hochbau) | P0 | todo | Pilot rates ≥70% of a week's alerts "relevant" (feedback buttons exist) |
| 2.3 | Region filter by Kreis/radius, not only NUTS prefix | P1 | todo | Profile accepts PLZ + km |
| 2.4 | Deadline reminders (Angebotsfrist, Rückfragefrist, Bindefrist) for saved tenders, by email | P0 | todo | Reminder 7 and 2 days before each deadline (configurable) |
| 2.5 | Certificate-expiry reminders from the document library | P0 | todo | Email 60/30 days before `valid_to`; also when expiry falls before an open tender's deadline |
| 2.6 | Microsoft Teams webhook as second notification channel | P2 | todo | Owner asked for it later, not now |
| 2.7 | Alert feedback feeds ranking (pgvector similarity to profile + references) | P2 | todo | |
| 2.8 | Match score per notice (CPV, keywords, region, value, firm certificates) shown in inbox and digest with a German label ("Passt gut") | P1 | todo | Digest sorted by score; feedback from 2.2 moves scores |
| 2.9 | Per-alert "auto-save strong matches": above a score, save the tender and fetch its documents overnight (needs 1.8) | P1 | todo | Morning digest links to finished summaries |

## 3. Document analysis (the core)
| # | Item | Prio | Status | Acceptance |
|---|---|---|---|---|
| 3.1 | Real LLM provider: OpenAI behind the gateway, prices per model in config, metering stays exact | P0 | in progress | Real tender analysed end to end; cost per tender logged |
| 3.2 | Section-first extraction with JSON schema: section map (cheap model), per-section extraction, merge, validate | P0 | todo | All fields of the data-flow schema extracted with page + quote |
| 3.3 | Low-confidence handling: schema failure or missing quote → "bitte prüfen" banner, never silent | P0 | todo | No fact without a quote is shown as certain |
| 3.4 | Scanned PDFs: Docling (or OCR) in the sidecar image, used only when no text layer | P0 | todo | Golden-set scans parse; image size documented |
| 3.5 | GAEB X83/X84 and XLSX Leistungsverzeichnis parsing (Go) | P1 | todo | LV positions listed; LV not sent to the LLM in full |
| 3.6 | Pipeline robustness: per-file failure does not fail the tender; re-run single file; progress "Dokumente gelesen 12/30" | P0 | todo | Corrupt file shows an error on that file only |
| 3.7 | Nachträge / Bieterfragen: uploading a later document re-runs extraction and shows what changed | P1 | todo | Changed deadline is highlighted |
| 3.8 | Cost control: caching, cheap model for routing, strong model only for deadlines/criteria | P1 | todo | Median cost per tender ≤ EUR 1.50 on golden set |
| 3.9 | Page-window chunking (start: 5 pages, 1 overlap) with page markers kept; baseline that 3.2 section-first must beat. See `docs/research/extraction-gaps.md` | P0 | todo | A 300-page document extracts without truncated JSON; recall chunked vs whole-document reported by 4.2 |
| 3.10 | Candidate-first extraction: open `other_requirement` kind so requirements outside the 14 fixed kinds are kept, not dropped by `ValidateKinds`; relevance filtering per firm as a separate step | P0 | todo | No model output is silently discarded; unknown kinds show as "sonstige Anforderung" |
| 3.11 | Merge and dedup facts across chunks and across files of one tender (cluster, then strong model or rules decide); conflicting values (two different deadlines) flagged, not merged | P0 | todo | Same deadline from 3 files shows once with 3 sources; conflicts get "bitte prüfen" |
| 3.12 | Prompt basics: 2–5 few-shot examples, German vs English instructions, prompt length; prompts in versioned files, not Go constants | P1 | todo | Variants compared in 4.2 report |
| 3.13 | Decision-model seam in the LLM gateway (`Gateway.Decide`, OpenAI + mock, metered). ADR 0012 | P0 | done | Unit tests; no step uses it yet |
| 3.14 | Document type routing + page-window gating with the decision model (spec steps 6–7), on top of 3.9 | P0 | todo | Recall with vs without gate and cost per tender in the 4.7 report; gate skips pages only when ≥ 99 % of gold-relevant pages pass |
| 3.15 | Fact verification by the decision model (`mandatory`, `supported_by_quote`) replaces LLM self-confidence (spec step 11) | P1 | todo | Calibration of "bitte prüfen" threshold documented with 4.6 |
| 3.16 | Notice trade classification once per notice by the decision model, tenant matching in SQL (spec steps 3–4); feeds 2.2 | P1 | todo | Classification cost per day logged on the platform tenant |
| 3.17 | Checklist evidence matching and form field mapping by a decision-model `choice` when code finds no match (spec steps 14, 17). Built as predicate questions per open pair, ADR 0014 | P1 | in review | Matches show as "gefunden, bitte bestätigen", never as certain |
| 3.18 | Firm-defined questions: per-firm list of extra questions answered with page + quote on every tender, next to the fixed schema | P1 | todo | A custom question shows an answer with source on a golden-set tender |

## 4. Evaluation (success criterion)
| # | Item | Prio | Status | Acceptance |
|---|---|---|---|---|
| 4.1 | Golden set: 30 real Bau/Brandschutz tenders with hand-labelled deadlines and mandatory criteria | P0 | todo (human + agent) | Labels reviewed by the owner or a pilot; stored outside the public repo if confidential |
| 4.2 | Eval harness: `make eval` runs extraction on the golden set and reports recall/precision per field | P0 | todo | Report per tender and total; failures link to page |
| 4.3 | Reach ≥95% recall on deadlines and mandatory criteria | P0 | todo | Harness report attached to the go-live PR |
| 4.4 | Eval in CI on a small public subset to catch regressions | P1 | todo | CI fails if recall drops |
| 4.5 | Labelling guideline: what counts as a deadline and a mandatory criterion (incl. "obvious" ones); 2 tenders labelled by two people, disagreements resolved and written into the guideline | P0 | todo (human + agent) | Guideline in repo; agreement on the 2 tenders recorded |
| 4.6 | Scorer: matching rule for free-text requirements (embedding similarity or LLM judge, threshold calibrated on labelled pairs), deadlines exact; scorer unit tests with known errors (none, 1 FP, 1 FN, both) | P0 | todo | Scorer tests pass; threshold and calibration documented |
| 4.7 | Report = recall, precision, F1 as mean ± sd over ≥5 runs, plus latency, cost per tender and failure rate (invalid JSON, truncated output) | P0 | todo | One report shows all for every config |
| 4.8 | Model bake-off on our tenders before tuning prompts further: current OpenAI model vs at least two others (e.g. Gemini, Mistral, Claude; cheap + strong tier), whole document vs chunked. Informs, does not override, the owner's OpenAI choice | P0 | todo | Table in an ADR 0004/0010 update; owner decides |
| 4.9 | Eval review view: pick model/prompt/dataset, compare two runs on one tender, hits and misses highlighted on the source page | P1 | todo | Owner can judge a run without reading JSON |
| 4.10 | Hold-out split: ~1/3 of the golden set never used for prompt iteration, only for the go-live number in 4.3 | P1 | todo | Split recorded with the golden set |
| 4.11 | Flow evaluation on a fictional Brandschutz firm: `make eval` (scored, unattended) and `make eval-up` (click-through), `docs/eval/README.md` | P0 | in progress | Report lists recall, provenance, checklist and form scores; findings turned into backlog items |

## 5. Document library and readiness
| # | Item | Prio | Status | Acceptance |
|---|---|---|---|---|
| 5.1 | Permanent document library: uploaded certificates, references, past bids kept per firm with metadata and expiry | P0 | in progress | Files survive restarts and are reused across tenders |
| 5.2 | Auto-matching of tender requirements against library documents and past bids | P0 | in progress | Checklist links the matching document as evidence |
| 5.3 | Checklist on real extraction: manual override (mark ok / not needed) with audit entry | P0 | todo | Override survives re-analysis |
| 5.4 | Checklist export (PDF) to share with the team | P1 | todo | |
| 5.5 | Onboarding: first-run wizard for profile + first certificates/references; start from the firm's website URL (one LLM call drafts Stammdaten, trades, CPV + keyword alert, firm confirms) and show the last 30 days of NRW matches right away | P1 | todo | New pilot is set up in under 15 minutes; first matches visible before any upload |
| 5.6 | Connected sources: firm links its SMB share, NFS export, S3 bucket or SharePoint library; new and changed files land in the library automatically. Plugin registry, ADR 0015, local test setup `make up-sources` | P1 | in progress (needs a pilot share) | Real share of a pilot firm synced; SharePoint with a Sites.Selected app; credentials encrypted |

## 6. Forms
| # | Item | Prio | Status | Acceptance |
|---|---|---|---|---|
| 6.1 | Check templates against the forms pilots actually receive (observed 2026-12-18 in live NRW downloads: Land NRW 321/324/521/522/523/524/531/533a/533b/534a/534b, VHB 124/211/213/216/233, plus buyer-specific Preisblatt and Vordruck Referenznachweise; see `docs/research/nrw-documents.md`) | P0 | todo | Field list matches at least 3 real tenders from the golden set |
| 6.2 | Missing fields marked in the export and in the UI before export | P0 | done (verify on real data) | |
| 6.3 | PDF export next to DOCX | P1 | todo | |
| 6.4 | Bietergemeinschaftserklärung template | P2 | todo | |

## 7. Pilot readiness (hosting, accounts, legal)
| # | Item | Prio | Status | Acceptance |
|---|---|---|---|---|
| 7.1 | EU hosting: pick host, deploy compose stack, TLS, domain, daily DB + file backups with a tested restore | P0 | decision | Owner picks host/domain; restore drill done once |
| 7.2 | Keycloak production realm: invite-only accounts per firm, password reset mail, no demo users | P0 | todo | Pilot logs in with own account; `AUTH_MODE=dev` impossible in prod |
| 7.3 | Budget: EUR 100 cap per firm configurable by admin, usage visible in UI, warning email at 80%, clear message at 100% | P0 | todo (guard exists) | Cap hit blocks new analyses, everything else keeps working |
| 7.4 | Admin view: firms, usage, budget top-up, ingest health | P1 | todo | |
| 7.5 | Object storage (S3-compatible, EU) instead of local volume | P1 | todo | |
| 7.6 | Delete-on-request: delete a firm and all its data and files | P0 | todo | Verified by test; audit entry kept without content |
| 7.7 | Legal pages: Impressum, Datenschutzerklärung, AV-Vertrag (DPA) template for pilots, RDG disclaimer in footer | P0 | todo (owner reviews wording) | Shown before first login |
| 7.8 | Monitoring: alerts on failed ingest, failed pipeline jobs, mail bounces, error rate | P1 | todo | |
| 7.9 | Security pass: dependency scan, upload limits and file-type checks, rate limits, RLS tests on every table | P0 | todo | |

## 8. UI polish
| # | Item | Prio | Status | Acceptance |
|---|---|---|---|---|
| 8.1 | German copy review by a native speaker from the trade (Brandschutz terms) | P1 | todo | |
| 8.2 | Mobile-friendly layouts for inbox and tender page | P1 | todo | Usable on a phone at 375 px |
| 8.3 | PWA install (only if cheap, ADR 0009) | P2 | todo | |
| 8.4 | Q&A chat on one tender | P2 | todo | Later addition per UX spec |

## Open decisions for the owner
- **2.1** Production email provider and sender domain.
- **7.1** Hosting provider and domain for the pilots.
- Confirm ADRs 0002–0010 (most are still "proposed"); 0010 must be updated for OpenAI (owner chose it 2026-12-17).
- **7.7** Who reviews the legal wording (Impressum, Datenschutz, DPA, RDG disclaimer).

## Suggested order
1. Now (parallel): 1.1, 3.1, 5.1/5.2 (running), 4.1 golden set (needs the owner's tenders), decisions 2.1 and 7.1.
2. Then: 4.5 + 4.6 on 2–3 labelled tenders (don't wait for all 30), 3.9, 3.10, 3.11, 3.3, 3.6, 4.2/4.7, 4.8,
   then 3.2 only if it beats 3.9 → iterate to 4.3. This is the critical path.
3. In parallel with 2: 1.2, 1.3, 2.2, 2.4, 2.5, 5.3, 6.1.
4. Before the first pilot logs in: 7.1, 7.2, 7.3, 7.6, 7.7, 7.9, 2.1.
5. During pilots: P1 items, by pilot feedback.

## Out of scope for the PoC
Portal submission, price calculation (Kalkulation), legal assessment of exclusion risk, multi-user roles per firm,
billing/payment, regions outside NRW, trades outside Bau, native mobile or desktop apps.
