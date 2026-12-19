---
name: Signals spec
description: Event table every agent writes to; source for the UI trail, analytics (DWH) and evaluation
---
# Signals: one event stream for agents, UI and analytics

Status: implemented 2026-12-17 (table, helper, writers, `GET /tenders/{id}/signals`, DWH views; see
`observability.md`). SSE, `GET /signals?state=running` and `POST /tenders/{id}/seen` are still open, and the UI still
derives its trail on the client (`web/src/lib/signals.ts`, `ux.md` §5) until it switches to the API.

## Why
Every step of the system is an agent or a person doing something to a tender, document or fact. Today that is
spread over `pipeline_jobs`, `usage_events`, `audit_log` and row states, so the UI cannot show *what happened when*,
and there is no single table to analyse (recall per prompt version, time-to-ready, where experts correct the model).
One append-only table fixes both: the UI renders it as the agent trail, the DWH reads it as a fact table.

## Table (Postgres, RLS like all tenant tables)
```sql
CREATE TABLE signals (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,   -- ordering + SSE resume (Last-Event-ID)
    tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    at          timestamptz NOT NULL DEFAULT now(),
    actor       text NOT NULL,         -- agent: reader | analyst | checker | archivist | scout | digest; or user:<id>
    kind        text NOT NULL,         -- see catalogue; dotted, e.g. doc.parsed
    tender_id   uuid,                  -- scope (nullable: library docs, inbox)
    document_id uuid,
    subject     text NOT NULL DEFAULT '',   -- e.g. fact:<uuid>, requirement:<uuid>, notice:<uuid>
    run_id      uuid,                  -- groups the signals of one agent run (one job attempt)
    state       text NOT NULL DEFAULT 'done',  -- started | progress | done | failed | needs_input
    message     jsonb NOT NULL,        -- {key, params} rendered by the client catalog (i18n, like Message)
    data        jsonb NOT NULL DEFAULT '{}',   -- machine payload: counts, confidence, model, prompt_version, cost_cents
    trace_id    text NOT NULL DEFAULT '',  -- OTLP trace of the request or job that wrote it
    supersedes  bigint REFERENCES signals(id)  -- a re-run replaces an earlier result
);
CREATE INDEX signals_tender_idx ON signals (tenant_id, tender_id, id);
CREATE INDEX signals_kind_idx   ON signals (tenant_id, kind, at);
```
Append-only: a trigger rejects every UPDATE (the app role owns the table, so grants cannot enforce it); tenant
deletion cascades. Do not store document text or
personal data in `message`/`data` beyond names already in the tender; quotes stay in `tender_facts`.

## Catalogue (first set)
| kind | actor | state | data |
|---|---|---|---|
| `doc.uploaded` | user | done | filename, bytes, sha256 |
| `doc.parse` | reader | started/progress/done/failed | pages_done, pages_total, ocr (bool) |
| `extract.run` | analyst | started/progress/done/failed | chunk, chunks, model, prompt_version, tokens_in/out, cost_cents |
| `decision.made` | any agent | done | question_version, choice, probability, model (OpenAI Decisions API, draft PR #14) |
| `fact.found` | analyst | done / needs_input | fact_id, kind, confidence, prompt_version, question_version + probability when a Decisions call set it, reason (quote_not_found, low_confidence, conflict) |
| `checklist.evaluated` | checker | done | ok, missing, expiring, unclear |
| `requirement.gap` | checker | needs_input | requirement_id, type, mandatory |
| `library.match` | archivist | done | requirement_id, document_id |
| `similar.found` | archivist | done | count, best_score |
| `fact.confirmed` / `fact.corrected` / `requirement.overridden` | user | done | before, after |
| `tender.status` | user | done | from, to |
| `alert.created` / `alert.feedback` | scout / user | done | score, fit / relevant |
| `budget.warning` | gateway | needs_input | used_cents, cap_cents |
| `llm.call` / `decision.batch` | gateway | done | task, provider, model, prompt_version, tokens_in/out/cached, cost_cents, duration_ms |
| `pipeline.job` | analyst | done / failed | job_kind, outcome, duration_ms, queue_wait_ms |
| `requirement.gap` | checker | needs_input (mandatory) / done | requirement_id, type, status, mandatory |
| `review.withdrawn` | analyst | done | reason=rerun, kind (supersedes an open review item) |
| `doc.uploaded` / `doc.deleted` / `analysis.requested` | user | done | filename, bytes, sha256, scope, duplicate |
| `tender.created` / `form.exported` / `library.adopted` / `vault.updated` | user | done | ids, form, missing_fields, entity, op |
| `ingest.source` | ingest (no tenant) | done / failed | source, fetched, created, updated, unchanged, invalid |
| `digest.sent` | digest | done / failed | alerts |
| `agent.tool` | assistant (sidebar chat) | done / failed | tool, duration_ms; subject `chat:<thread id>`; one per tool call, see `chat.md` |
| `chat.thread` | user | done | op (created / deleted); subject `chat:<thread id>`; message text never copied |
| `doc.uploaded` (scope `source`) | archivist | done | filename, bytes, sha256, sourceId, sourceKind, path, duplicate; one per file a connected source imported |
| `source.sync` | archivist | done / failed | kind, status (ok/failed/budget), counts (seen, imported, duplicates, unchanged, skipped, deferred, failed), durationMs; subject `source:<id>` |
| `source.connected` / `source.updated` / `source.disconnected` / `source.sync_requested` | user | done | kind, name, enabled, intervalMinutes; never settings or secrets |

`tenant_id` is NULL only for system signals (`ingest.source`); RLS hides them from firms.

`needs_input` signals are the server-side source of the review queue (`ux.md` §4.3); resolving them writes the user
signal with `supersedes` pointing at it.

## API
- `GET /tenders/{id}/signals?after=<id>` → `Signal[]` (oldest first).
- `GET /signals/stream?tender=<id>` → Server-Sent Events, `id:` = signal id, resume with `Last-Event-ID`.
  The Go API listens on Postgres `LISTEN signals_<tenant>`; writers `NOTIFY` after insert. Fallback for the client:
  poll `after=` every 2 s.
- `GET /signals?state=running` → counts for the agent pulse in the app frame.
- `POST /tenders/{id}/seen` → stores the user's last seen signal id ("new since your last visit").

Client type (contract-first in `api/openapi.yaml`):
```yaml
Signal: { id: int64, at: date-time, actor: string, kind: string, state: enum, tenderId?, documentId?, subject: string,
          message: Message, data: object }
```

## Writers
Every agent writes through one helper `signals.Emit(ctx, tx, Signal)` in the same transaction as its state change,
so the trail never disagrees with the data. Pipeline worker, checklist, scan, ingest/alerts, LLM gateway (cost),
HTTP handlers for user actions.

## Analytics (DWH)
`signals` is the fact table. Views first, no separate warehouse in the PoC:
`v_extraction_runs` (per run: model, prompt, tokens, cost, duration), `v_review_load` (needs_input per tender and
time-to-resolve), `v_corrections` (fact.corrected by kind and prompt_version = where the model is wrong; feeds 4.x
eval). Later export nightly to an analytics schema or Parquet if volume requires.
