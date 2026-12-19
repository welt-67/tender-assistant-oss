---
name: Technical options
description: Extraction, ingestion, matching, proof vault, architecture sketch
---
# Technical research (2026-12-17). Mostly background knowledge, [unverified] unless noted

## Extraction pipeline
Unzip, route by type (GAEB XML direct, XLSX openpyxl, DOCX/PDF Docling, vision-LLM fallback on low confidence),
schema-based LLM extraction (deadlines, Eignungskriterien, Zuschlagskriterien, Ausschlussgründe, forms, lots, CPV),
each field with source page + quote. Section-first pass for long docs. Golden set of 30-50 German tenders, per-field
precision/recall, near-100% recall on deadlines and mandatory criteria, CI regression.
Parsers: Docling (MIT, self-host), Unstructured, Mistral OCR, Azure Document Intelligence, Claude PDF input. No German benchmark found.
EU hosting: hyperscaler EU regions, Mistral, self-hosted open weights; DPA + zero retention.

## Ingestion
TED API (verified) and Datenservice (verified existence, details open) first; RSS/email alerts; Playwright last
(ToS check; user-side login preferred, legal review needed). Normalise to own model (CPV, NUTS, procedure), keep raw.

## Matching
SQL hard filters (CPV, NUTS, deadline, value), pgvector + German full-text for ranking, LLM eligibility check only
on shortlisted tenders. Store relevance feedback from day one.

## Proof vault
Company, Reference, Certificate (expiry reminders), Bid, Document chunks, FormTemplate. Structured fill first, RAG for
free text, never assert unknown facts, mandatory human review. Per-tenant encryption, audit log.

## Architecture sketch
Sources -> ingest workers (Go adapters) -> S3 raw + Postgres notices -> matcher -> alerts.
Doc fetch -> Docling sidecar -> LLM gateway -> tender_facts. Vault -> drafting -> DOCX/PDF export.
Go API (OpenAPI) <- Expo web. Keycloak orgs = tenants, RLS, Postgres job queue (e.g. River), OTLP per stage and LLM call.
