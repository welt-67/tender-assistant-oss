---
name: Architecture overview
description: Services, components, tenancy, deployment shape for tender-assistant
---
# Architecture overview

Status: proposed. Stack follows the software factory (Go, Postgres, Keycloak, OTLP to LGTM, OpenAPI contract-first,
one Expo codebase). PoC cut: one deployable Go service plus two workers and one Python sidecar.

```text
            +-------------------+       +----------------------+
 Sources -> | ingest worker (Go)| ----> | Postgres (+pgvector) |
 TED, Datenservice,  adapters   |       | notices, tenants,    |
 vergabe.nrw.de     per source  |       | vault, facts, jobs   |
            +-------------------+       +----------+-----------+
                                                   |
 Expo web (i18n) <--OpenAPI--> API service (Go) <--+--> object storage (S3, EU): raw notices, uploads, exports
        ^                         |   |
        | Keycloak (OIDC)         |   +--> job queue (Postgres) --> doc-pipeline worker (Go)
        +-------------------------+                                   |  calls
                                                         parser sidecar (Python, Docling)
                                                                      |
                                                         LLM gateway (Go package) --> EU-region LLM provider
 All components emit OTLP (service.name, project=tender-assistant) -> LGTM
```

## Components
| Component | Responsibility |
|---|---|
| API service | OpenAPI-defined REST, auth, tenants, tender/vault/checklist CRUD, exports. Modular packages: `notices`, `alerts`, `tenders`, `vault`, `checklist`, `forms`, `billing`. |
| ingest worker | One adapter per source implementing `Fetch(since) -> []RawNotice` and `Normalize(raw) -> Notice`. Stores raw + normalised. Idempotent by (source, source_id, version). |
| doc-pipeline worker | Jobs: unpack ZIP, route by file type, call parser sidecar, run LLM extraction, validate against schema, store `tender_facts` with provenance. |
| parser sidecar | Python + Docling behind a small HTTP API; PDF/DOCX/scan to structured text/tables with page numbers. GAEB X83 and XLSX are parsed in Go. See ADR 0003. |
| LLM gateway | One Go package: provider routing (EU region), model per task, prompt/schema versioning, retries, caching, per-tenant token metering and budget guard, OTLP spans per call. |
| matcher | SQL hard filters (CPV, NUTS, value, deadline) then pgvector + German full-text ranking; LLM eligibility check only on shortlisted tenders. |
| notifier | Daily digest email, deadline and certificate-expiry reminders. |
| web client | Expo web, German UI, i18n catalogs from day one, generated API client. |

## Cross-cutting
- Tenancy: Keycloak organisation = tenant. `tenant_id` on every tenant table, Postgres row-level security. Notices and extracted public tender facts are global; vault, checklists, drafts and usage are per tenant.
- Provenance: every extracted fact stores document id, page, quote, model, prompt version, confidence.
- Human in the loop: nothing is marked "ready" or filled into a form without user confirmation. No legal verdicts (RDG), see ADR 0005.
- Observability: spans per ingest run, pipeline stage and LLM call; metrics for extraction recall on the golden set, tokens and cost per tender, alert relevance feedback.
- Hosting: EU region only; secrets outside the repo; per-tenant encryption for vault files; audit log of vault access.
- Open questions: queue library (River vs plain SKIP LOCKED), object storage provider, which EU LLM provider (ADR 0004).
