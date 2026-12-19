# tender-assistant

AI assistant that helps small German construction firms (PoC: Brandschutz in NRW) find public tenders, understand
them and prepare their bids. It prepares; the user decides and submits on the portal. No legal advice (ADR 0005).

- Idea file: `backlog/095-tender-assistant-for-small-bidders.md` in `welt-67/software-ideas`.
- Status: **first end-to-end PoC** running on mocked data. Licence: AGPL-3.0-only (`LICENSE`, ADR 0001).
- Start with `docs/poc-plan.md`, `docs/specs/`, `docs/decisions/` (ADR 0010 lists the PoC build choices).

## Run it locally

Needs only Docker with Compose (Docker Desktop on macOS, Intel or Apple Silicon; all images are multi-arch).
Every `make` target that runs the app, the eval or the browser tests works without Go, Python or Node on your
machine; they run in containers.
If a local Postgres already uses port 5432 (common with Homebrew or Postgres.app), run `POSTGRES_PORT=5433 make up`.

```sh
make up        # demo mode, no login: http://localhost:8090
make up-auth   # same, with Keycloak login (demo / demo; a second tenant: zweitfirma / demo)
make up-all    # plus Grafana LGTM for traces, metrics and logs: http://localhost:3000
make up-sources  # plus local S3, SMB and NFS servers to try "Ablage verbinden" (see below)
make down      # stop; `make reset` also deletes the data
```

| Service | URL | Notes |
|---|---|---|
| Web app + API | http://localhost:8090 | Go binary serves the Expo web build and `/api` |
| Mailpit | http://localhost:8025 | daily digest emails land here |
| Keycloak | http://localhost:8081 | realm `tender`, admin / admin |
| Postgres | localhost:5432 | app role `tender` / `tender` (not a superuser, so row-level security applies) |

### Connected sources (S3, SMB, NFS)
`make up-sources` copies the sample company documents into `dev/sources/Nachweise/` and serves that folder three
ways. Drop more files into `dev/sources/` and they appear in all three. On **Dokumente → Ablage verbinden** use:

| Plugin | Settings | Login |
|---|---|---|
| S3-Speicher (Versity S3 Gateway) | endpoint `http://s3:7070`, bucket `firma`, prefix `Nachweise` | `tender` / `tender-local-only` |
| Netzlaufwerk (SMB, Samba) | host `samba`, share `docs`, folder `Nachweise` | `tender` / `tender` |
| NFS-Freigabe (NFS-Ganesha) | host `nfs`, export `/docs`, folder `Nachweise` | none (copied in every 20 s) |

From the Mac itself the same servers listen on `localhost:7070`, `localhost:4445` and `localhost:2049`;
`make test-sources` runs the connector tests against them. SharePoint has no local stand-in (ADR 0015).

### Demo walk-through (5 minutes)

1. **Eingang**: fictional NRW notices are ingested at start and matched against the demo firm's profile
   (CPV, region NRW, keywords). Each alert shows fit and reasons. Bavaria, expired, cleaning and sewer notices are
   filtered out on purpose.
2. Open **Erneuerung der Brandmeldeanlage Gesamtschule Rheinfeld-Süd** → *Merken und öffnen*.
3. Tab **Dokumente** → upload `fixtures/documents/DEMO-2027-BMA-014/Vergabeunterlagen.pdf`. The worker parses it via the
   Python sidecar and extracts facts through the LLM gateway (mock provider by default).
4. **Zusammenfassung**: deadlines, eligibility, award criteria, contract terms. Every fact has a source chip that opens
   the page with the quote highlighted; facts whose quote is not found on the page get a yellow "please check" banner.
5. **Anforderungen**: readiness checklist against the vault. The demo vault is built to show every state: DIN 14675 ok,
   only 2 of 3 references, liability insurance expiring before the deadline, Unbedenklichkeitsbescheinigung missing,
   optional PQ-VOB missing.
6. **Unterlagen**: download prefilled DOCX drafts of Eigenerklärung and Referenzliste (missing VAT id stays marked).
7. **Nachweise**: add a certificate or reference, go back to the checklist and see it change.
8. **Dokumente** in the top bar (ADR 0011): upload the files in `fixtures/library/` (PDF or TXT). Each is kept, classified and
   analysed once: the insurance confirmation (5 Mio. coverage, valid to 2030), the tax certificate and the reference
   letter close the checklist gaps from step 5 with a source chip each, and the old offer becomes a past bid. The
   inbox now shows, per notice, similar past bids and whether the proofs the notice names are on file.
   Mark a tender as *Abgegeben* and it is matched against new notices as well.
9. **Einstellungen**: alert profile and the per-tenant AI budget (EUR 100) with every metered call.
10. *Tages-E-Mail jetzt senden (Demo)* on the inbox sends the digest; read it in Mailpit.

### Use a real LLM (OpenAI)

The default `mock` provider is a rule-based stand-in, so the stack and tests run offline without a key.
The real provider for now is OpenAI (ADR 0010). To switch it on:

```sh
cp .env.example .env      # .env is gitignored; never commit a key
# edit .env: set OPENAI_API_KEY=sk-...
make up
```

`docker compose logs worker` then shows `llm=openai-compatible:gpt-6.1-terra`. Override the model with `LLM_MODEL`
and keep `LLM_PRICE_IN_CENTS` / `LLM_PRICE_OUT_CENTS` (euro cents per million tokens) in line with OpenAI's price list
so metering stays honest. Remove the lines from `.env` (or set `LLM_PROVIDER=mock`) to go back to the mock.

Any other OpenAI-compatible API still works with `LLM_PROVIDER=openai-compatible LLM_BASE_URL=... LLM_MODEL=...
LLM_API_KEY=...`. Do not use real pilot documents before the data-protection points in ADR 0004 are settled for
OpenAI (DPA, EU data residency, zero retention).

## Develop

```sh
docker compose up -d postgres sidecar mailpit       # dependencies only
DATABASE_URL=postgres://tender:tender@localhost:5432/tender?sslmode=disable SEED_DEMO=true ADMIN_ENABLED=true \
  go run ./cmd/tender serve                         # API + worker on :8090
cd web && npm ci && EXPO_PUBLIC_API_URL=http://localhost:8090 npm start   # Expo dev server
```

`make generate` regenerates the Go server types and the TypeScript client from `api/openapi.yaml` (contract first).

### Real NRW notices

`INGEST_SOURCES=fixtures,vergabe-nrw` (or `make up-nrw`) adds the real notices of the six vergabe.NRW marketplaces
from their daily open-data exports (licence DL-DE Zero 2.0, see `docs/research/nrw-open-data.md`). Only open calls
for competition with a future deadline are kept (about 1,000 on 2026-12-17). Each marketplace is downloaded at most
every `NRW_MIN_INTERVAL` (default `6h`); a failing marketplace is retried and then skipped without stopping the run.
`go run ./cmd/tender ingest` runs one import by hand.

### Tests

With only Docker installed:

```sh
make test-docker   # Go, sidecar and web tests inside containers
make test-browser  # Playwright clicks through the app in Chromium (desktop + phone) on a throwaway stack, mock AI
make tools-shell   # a shell with Go, Python and the test tools, repo mounted at /src
```

With Go, Python and Node installed:

```sh
make test       # Go unit tests, sidecar pytest, web i18n check + typecheck
make test-e2e   # Go end-to-end against Postgres: ingest → alerts → upload → pipeline → checklist → forms,
                # plus tenant isolation and the budget guard (needs `docker compose up -d postgres`)
make test-live-nrw  # downloads today's vergabe.NRW exports and checks parsing quality (needs internet)
```

## Layout

| Path | What |
|---|---|
| `api/openapi.yaml` | API contract; source of generated code |
| `cmd/tender` | single binary: `serve` (roles api, worker), `migrate`, `seed`, `ingest`, `digest` |
| `internal/` | modules: `ingest`, `alerts` (matching + digest), `pipeline`, `parser`, `extract`, `llm` (gateway, metering, providers), `checklist`, `forms`, `vault`, `auth`, `httpapi`, `db` |
| `db/migrations` | goose migrations (embedded); row-level security on all tenant tables |
| `sidecar/` | Python parser sidecar (FastAPI; pypdf/python-docx; Docling optional) |
| `web/` | Expo Router client (web first), German catalog in `src/i18n/de.json` |
| `fixtures/` | fictional notices and tender documents (see `fixtures/README.md`) |
| `deploy/` | Keycloak realm and Postgres init for the local stack |
