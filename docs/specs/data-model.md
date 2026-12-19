---
name: Data model
description: Core tables and relations for tender-assistant
---
# Data model (sketch; the migrations are the source of truth once they exist)

Global: `sources`, `notices`, `notice_versions`, `notice_cpv`, `raw_payloads`.
Per tenant (all with `tenant_id`, RLS): `tenants`, `users`, `profiles`, `alerts`, `saved_tenders`, `documents`,
`pipeline_jobs`, `tender_facts`, `requirements`, `checklist_items`, `vault_company`, `vault_references`,
`vault_certificates`, `vault_files`, `form_templates`, `form_drafts`, `usage_events`, `audit_log`.

| Table | Key columns |
|---|---|
| notices | id, source, source_id, version, title, buyer, cpv[], nuts, procedure, value_eur, deadline_at, portal_url, lang, raw_ref |
| profiles | tenant_id, trades[], cpv_prefixes[], nuts_center, radius_km, value_min/max, embedding |
| alerts | tenant_id, notice_id, score, reasons jsonb, feedback (relevant/irrelevant/null), sent_at, scan jsonb (similar past bids, named proofs; ADR 0011) |
| documents | tenant_id, tender_id (NULL = library document), category, filename, mime, sha256, storage_ref, pages |
| document_facts | tenant_id, doc_id, kind (certificate/insurance/reference/turnover/past_bid), value jsonb, page, quote, model, prompt_version, confidence, needs_review, adopted_id |
| tenders | tenant_id, notice_id, status (preparing/submitted/won/lost/dropped), submitted_at |
| tender_facts | tenant_id, tender_id, kind, value jsonb, doc_id, page, quote, model, prompt_version, confidence, confirmed_by_user |
| requirements | tenant_id, tender_id, type (reference/turnover/certificate/insurance/form/other), params jsonb, mandatory, fact_id |
| checklist_items | requirement_id, status (ok/missing/expiring/unclear), evidence_ref, note |
| vault_references | tenant_id, project_name, client, trade, value_eur, period, description, contact (optional), approved_for_sharing, file_id |
| vault_certificates | tenant_id, type, issuer, valid_from, valid_to, file_id, remind_days[] |
| usage_events | tenant_id, tender_id, task, model, tokens_in/out, cost_eur, at |

Notes: embeddings live in pgvector columns; all user-visible strings and enums use message keys (i18n); money in
cents; timestamps UTC with Europe/Berlin display. Personal data (contact persons, staff CVs) is minimised and deletable.
