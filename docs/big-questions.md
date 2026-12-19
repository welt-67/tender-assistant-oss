# Big questions

Each has a current leaning (from the first research round, see `docs/research/`) and open items for the owner.

## 1. Architecture of services
Leaning: modular Go monolith + two workers (ingest, document pipeline), Python sidecar for document parsing
(needs an ADR, stack allows Python for prototypes only), Postgres-based job queue, LLM gateway package, Keycloak
orgs as tenants with Postgres row-level security, OTLP everywhere (`project=tender-assistant`).
Open: is a Python sidecar acceptable? Modular monolith vs services?

## 2. Where does data come from
Leaning: (a) TED API v3 (above-threshold only, no key, 700 req/min fair use); (b) Datenservice Oeffentlicher Einkauf
/ Bekanntmachungsservice (eForms-DE, includes below-threshold where platforms connect); (c) portal adapters last.
~88% of German awards are below EU thresholds, so (b) is critical. Tender documents sit behind portals
(DTVP, evergabe-online, Vergabe24, subreport, vergabe.nrw...) and often need registration.
Open: Datenservice endpoints and licence; portal ToS; central scraping vs user-side agent with the user's own login.

## 3. UI/UX for simple business people
Leaning: checklist-centred, not chat-centred. Daily digest, traffic-light "can we bid?", required-document
checklist with status, deadline calendar, "build package" button. Single-user workflow, price 49-99 EUR/month
(cheap alerts cost 20-90 EUR/month; AI bid prep is priced for bid teams).
Open: German-only? Mobile-first alerts? Who is the first user segment (cleaning, IT, security)?

## 4. Tooling and AI infrastructure for extraction and portals
Leaning: route by file type (GAEB XML direct, XLSX, Docling for PDF/DOCX, vision-LLM fallback), schema-based LLM
extraction with page+quote provenance per field, hand-labelled golden set of 30-50 tenders as CI regression,
EU-region LLM hosting with DPA and zero retention. Normalise to own model (CPV, NUTS, procedure type), keep raw.
Matching: SQL filters + pgvector + German full-text; LLM eligibility check only on shortlisted tenders.
Open: which LLM/hosting; build the golden set from which tenders; scanned documents share.

## 5. Company information and past projects ("proof vault")
Leaning: structured first (company, references, certificates with expiry reminders, past bids, form templates),
RAG only for free-text. LLM may draft but never assert facts not in the vault; unknowns are marked missing.
Mandatory human review (false Eigenerklaerungen can cause exclusion). Per-tenant encryption, audit log.
Open: ESPD/EEE and Praequalifikation (PQ-VOL) pre-fill; GDPR for staff CVs.

## Cross-cutting questions for the owner
1. Legal: RDG opinion before launch? Product stays "extract, check, fill", no individual legal advice.
2. Scope: prepare bids only, or also submit? Portals have no uniform submission API; leaning prepare-only.
3. Validation: talk to ~10 target businesses first (software-ideas rule). Do you have access to any?
4. Open source: see ADR 0001 and the separate thread.
5. Segment and first region (Bundesland) to limit portal adapters?
