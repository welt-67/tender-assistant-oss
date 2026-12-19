# 0010: PoC build choices (mock-first)
Status: proposed (2026-12-17), needs owner review; item 1 (OpenAI) decided by the owner 2026-12-17

Context: the owner asked for a first end-to-end PoC with all services, frontend, tests, mocked data and a local setup,
optimised for speed ("a rewrite is cheap"). ADRs 0003, 0004 and 0008 leave the parser engine, the LLM provider and the
data sources open until the golden set and the licence checks exist.

Decision (for the PoC build only; each item is a config switch, not a rewrite):
1. **LLM**: `mock` (default) is a deterministic rule-based extractor so the stack runs offline and tests are stable.
   **The real provider is OpenAI, for now (owner decision, 2026-12-17)**, replacing the earlier Mistral suggestion:
   `LLM_PROVIDER=openai` with `OPENAI_API_KEY` from a gitignored `.env`, default model `gpt-6.1-terra` (USD 1 / 5 per
   million tokens on 2026-12-16, metered by default as EUR 1 / 5). `openai-compatible` remains for any other
   `/chat/completions` API, so Mistral, Azure OpenAI EU or IONOS stay a config change. The model is still to be checked
   on the golden set (ADR 0004). Open before real pilot documents: OpenAI DPA, EU data residency (+10 % on newer
   models) and zero data retention.
2. **Parser sidecar**: FastAPI with pypdf (PDF text layer) and python-docx. Docling stays the target engine
   (`PARSER_ENGINE=docling`) but is not installed by default because it pulls in PyTorch (~2 GB). Scanned PDFs need it.
3. **Sources**: only a fixture adapter with fictional NRW notices. TED, Datenservice and vergabe.nrw.de adapters plug
   into the same `ingest.Adapter` interface after the licence checks (ADR 0008).
4. **Auth**: Keycloak realm import with a `tenant` user attribute mapped into the token; the API provisions the tenant on
   first login. `AUTH_MODE=dev` (no login, demo tenant) is the default for `make up` so the demo works without setup;
   `make up-auth` switches to Keycloak.
5. **Tenancy**: Postgres row-level security with `FORCE`, app connects as a non-superuser owner; workers use an explicit
   `app.system` flag only for cross-tenant job claiming, matching and digests.
6. **Queue**: plain Postgres `FOR UPDATE SKIP LOCKED` (no River yet).
7. **Storage**: local filesystem volume for uploads; parsed page text in Postgres. S3-compatible EU storage later.
8. **Matching**: SQL-side hard filters plus CPV/keyword scoring; pgvector ranking later.
9. **Client**: Expo Router web export served by the Go binary (one container, same origin); runtime `/config.json`
   decides demo vs Keycloak login.

Consequences: the demo is fully offline and reproducible; extraction quality shown in the demo says nothing about real
tenders until a real provider runs on the golden set. Items 1-3 must be revisited before pilots use real tenders.
