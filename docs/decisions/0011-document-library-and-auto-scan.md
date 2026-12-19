# 0011: Document library and automatic scan against past bids
Status: proposed (2026-12-17), needs owner review

Context: the owner asked that uploaded documents stay in the UI for good, that the important parts are extracted once,
and that new tenders are scanned automatically against the uploaded documents and against bids the firm already sent.
Until now documents only existed inside one tender, the vault was typed in by hand, and nothing remembered which
tenders the firm actually bid on.

Decision:
1. **One `documents` table for everything.** Tender documents keep `tender_id`; company documents (certificates,
   insurance confirmations, reference letters, past offers) have `tender_id NULL` and a `category`. The new
   **Dokumente** page lists both, newest first. Documents stay until the user deletes them (library) or the tender.
   Same file uploaded twice (same SHA-256) is stored once.
2. **Library extraction** is a second job kind in the existing Postgres queue (`pipeline_jobs.document_id`). It runs
   the prompt `extract_company_facts.v1` through the LLM gateway (metered, budget-guarded) and stores
   `document_facts` with the same provenance rules as tender facts (page + verbatim quote, low confidence flagged).
   Kinds: certificate, insurance (incl. coverage sum), reference, turnover, past_bid. The category follows from the
   facts. The mock provider has rules for these so the demo works offline.
3. **Library facts count as evidence without copying.** The checklist treats trusted library facts (not flagged for
   review) like vault entries and links each to its source page. For insurance the coverage sum is now really checked
   when the document states it. "In Nachweise übernehmen" copies a fact into the vault when the user wants it there
   (needed for the Referenzliste form, which reads the vault).
4. **Bid outcome on tenders** (`preparing`, `submitted`, `won`, `lost`, `dropped`). Submitted, won and lost tenders,
   plus past-bid documents in the library, are the firm's **past bids**.
5. **Automatic scan** (`internal/scan`) of every alert: similar past bids and the proofs the notice text names
   (DIN norms, VdS, Handwerksrolle, PQ-VOB) checked against vault and library. Stored on `alerts.scan`, shown in the
   inbox. It runs after each ingest for changed notices, and for the whole tenant after a library document is
   analysed or deleted, a bid outcome changes or the profile changes. It is deterministic and costs no tokens:
   similarity = shared CPV (exact 0.4, 5 digits 0.3, 4 digits 0.15) + shared title/description terms (up to 0.45)
   + same buyer (0.2), shown from 0.35. Embedding ranking (pgvector) can replace the score later.

Consequences: a firm uploads its proofs once and every later tender and alert uses them. The full requirement check
still needs the tender documents (uploaded by the user, or fetched once real sources allow it); the alert scan only
sees the notice text. Library extraction quality on real documents is unknown until a real model runs on real
proofs; the mock rules cover only the fixture wording. Deleting a library document deletes its facts but not vault
entries already adopted from it.
