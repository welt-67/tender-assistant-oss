---
name: Data flow
description: How a notice becomes an alert, a tender page, a checklist and a bid package
---
# Data flow

## 1. Ingest (scheduled, per source)
Source API/feed -> adapter fetch -> raw payload stored (S3, immutable) -> normalise to `Notice`
(source, source_id, version, title, buyer, CPV[], NUTS, procedure_type, value, deadlines, portal_url, lots, language) ->
upsert; changed version creates a new `notice_versions` row and triggers re-alerting for saved tenders.
Dedup across sources by (buyer, title similarity, deadline) because TED and Datenservice overlap.

## 2. Match and alert
New notice -> for each tenant profile (trades, CPV prefixes, region/radius, value range): hard filter -> score
(pgvector similarity to profile + references, keyword hits) -> store `alert` with score and reasons -> daily digest.
User feedback (relevant / not relevant) is stored per alert and feeds ranking later.

## 3. Open a tender
User opens an alert -> tender page shows notice facts immediately. Full analysis starts when the user uploads the
Vergabeunterlagen (PoC: manual upload; the portal link is shown) -> `documents` -> `pipeline_job`.

## 4. Document pipeline
```text
upload ZIP/files -> unpack, hash, dedup -> route by type
  GAEB X83/X84, XLSX -> Go parsers          PDF/DOCX/scans -> parser sidecar (text, tables, page images)
  -> document type + page-window gating (decision model, docs/specs/decision-models-vs-llm.md): Bewerbungsbedingungen, LV,
     Vertragsbedingungen, Formblätter; which windows hold deadlines, criteria, forms
  -> per-window extraction on gated windows only (LLM with JSON schema) -> merge -> validate -> tender_facts (+ page, quote)
  -> low confidence or schema failure -> vision-LLM retry on the page, else flag "needs manual check"
```
Extracted schema: deadlines (Angebotsfrist, Bindefrist, Rückfragefrist, Ausführungsfristen), submission form
(elektronisch/Textform), Eignungskriterien (Referenzen count/age/value, Umsatz, Zertifikate, Versicherungen,
Präqualifikation), Zuschlagskriterien and weights, Ausschlussgründe, required forms and attachments, lots,
Vertragsstrafen, Gewährleistung, contact.

## 5. Readiness checklist
Each `requirement` (from tender_facts) is matched to vault evidence: ok (evidence linked), missing, expiring
(certificate valid_to before deadline), or unclear (needs human). Output is a checklist plus deadline calendar entries;
wording is never "you will be excluded", only "requirement X has no evidence".

## 6. Form prefill and export
Known form templates (Eigenerklärung, Referenzliste, Bietergemeinschaft) filled from vault fields; unknown fields stay
empty and are marked. Free-text parts are drafts with the sources shown. Export DOCX/PDF. User reviews and submits on the
portal themselves.

## 7. Metering
Every LLM call writes a `usage_event` (tenant, tender, task, model, tokens, cost estimate); the budget guard blocks
at the tenant cap (PoC EUR 100) and tells the user.
