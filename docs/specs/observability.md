---
name: Observability spec
description: What every part of the system emits over OTLP and into the signals table, and the rules for new code
---
# Observability: OTLP for operations, signals for the product

Status: implemented 2026-12-17 (draft PR, branch `otel-signals`).

Two channels, on purpose:

| | OTLP (traces, metrics, logs) | `signals` table (Postgres) |
|---|---|---|
| Question it answers | Is the system healthy and fast? Where did this request spend its time? | What happened to this tender, who did it, how sure was it, what did it cost? |
| Reader | Grafana LGTM (`make up-all`, http://localhost:3000) | UI agent trail, DWH views, eval |
| Retention | Short, sampled later | Forever, append-only, per firm (RLS) |
| Link | `trace_id` column on every signal | span event `signal` with `signal.id` |

## Traces
- Propagation: W3C `traceparent` + baggage, set globally in `internal/telemetry`.
- Inbound HTTP: `otelhttp`; span renamed to `METHOD /route` with `http.route` and `tenant.id` after routing.
- Outbound HTTP: `http.DefaultTransport` is wrapped, so the parser sidecar, OpenAI and the vergabe.NRW downloads are
  child spans and the sidecar continues the same trace.
- Postgres: every query via `otelpgx` (statement, no parameters). Pool stats as metrics.
- Pipeline: `pipeline.job` → `pipeline.parse` / `pipeline.extract` / `pipeline.rescan` → `llm.<task>` / `decide.<task>`.
- Ingest: `ingest.run` → `ingest.source` per adapter; alerts `digest.run` → `smtp.send`; `scan.alerts`.
- Connected sources: `source.check`, `source.sync`, `source.walk`, `source.download` spans with `source.kind`.
- Sidecar: FastAPI instrumentation + `parser.parse` span (pages, empty pages, bytes).

## Metrics (custom)
| Metric | Type | Attributes | Use |
|---|---|---|---|
| `llm.calls` | counter | llm.kind, task, provider, model, outcome | error rate per task/provider |
| `llm.tokens` | counter | llm.kind, task, model, direction (in/out/cached) | token volume |
| `llm.cost` (cent) | counter | task, model, tenant.id | cost per firm vs €100 pilot cap |
| `llm.duration` | histogram | llm.kind, task, provider, model | provider latency incl. retries |
| `llm.retries` | counter | task | flaky provider |
| `decision.probability` | histogram | task, decision.type, decision.refused | calibration drift of decision models |
| `pipeline.jobs` | counter | job.kind, outcome (done/failed/budget_exceeded) | failure rate |
| `pipeline.job.duration`, `pipeline.queue.wait`, `pipeline.stage.duration` | histogram | job.kind / stage | time to ready, worker saturation |
| `pipeline.queue.depth` | gauge | state, job.kind | backlog |
| `parser.documents`, `parser.pages` (worker) / `parser.duration`, `parser.bytes`, `parser.empty_pages` (sidecar) | counter/histogram | outcome, format, engine | parse failures, OCR need |
| `extract.facts`, `extract.confidence` | counter/histogram | fact.kind, needs_review, scope | review load and confidence by fact kind |
| `checklist.items` | counter | status | how often firms are ready vs gaps |
| `review.open` | gauge | signal.kind | open review queue across firms |
| `ingest.notices` | counter | ingest.source, outcome (fetched/created/updated/unchanged/invalid) | source health (backlog 1.2) |
| `ingest.source.runs`, `ingest.source.duration` | counter/histogram | ingest.source, outcome | failing exports |
| `sources.syncs`, `sources.sync.duration` | counter/histogram | source.kind, outcome (ok/failed/budget) | broken shares, expired SharePoint secrets |
| `sources.files` | counter | source.kind, outcome (imported/duplicate/unchanged/unsupported/too_large/deferred/failed) | what a sync actually did |
| `alerts.created`, `digest.emails` | counter | fit / outcome | alert volume, mail failures |
| `signals.emitted` | counter | signal.kind, signal.state, signal.actor | the event stream itself |
| Go runtime, `http.server.*`, `db.client.*` | standard | | |

`tenant.id` is only on `llm.cost` (3–5 pilot firms). Per-firm analysis otherwise belongs in SQL over `signals`.

## Logs
`slog` fans out to stderr and OTLP. Use `slog.*Context(ctx, …)` so the line carries trace and span ids.

## Signals
Table, API and catalogue: `signals.md`. Helper: `internal/signals`.
- `signals.Emit(ctx, tx, Signal)` in the **same transaction** as the state change; tenant comes from `app.tenant_id`
  unless `TenantID` is set (system transactions).
- `signals.Begin(ctx)` once per agent run (job, ingest, digest): all signals of that run share `run_id`.
- `signals.EmitNow` for failures after a rollback (best effort, logged).
- `signals.Resolve(ctx, tx, subject)` returns the open `needs_input` signal to put into `Supersedes`.
- `signals.Withdraw` supersedes open review items when a re-run replaces them.
- `llm.Observe` records metrics and the `llm.call` / `decision.batch` signal for any model call; new gateway entry
  points (chat steps) call it too.

## DWH views (security_invoker, so RLS applies)
`v_signal_runs` (one row per agent run), `v_extraction_runs`, `v_cost_daily`, `v_fact_quality`, `v_review_load`
(time to resolve), `v_corrections` (what the expert confirmed/corrected, joined to the model's prompt version and
confidence).

## Rules for new code
1. A new state change → a signal kind (add it to the catalogue in `signals.md`).
2. A new external call or agent step → a span named `<area>.<step>`.
3. A new loop, queue or model → a counter for outcomes and a histogram for duration, in the package's `telemetry.go`.
4. No document text or personal data in span attributes, metric attributes or signal `data`.

## Not done yet
- SSE stream and `GET /signals?state=running` (UX-1 rest), swapping the web trail to the API.
- Browser telemetry (traces start at the API; user actions are already signals server-side).
- Grafana dashboards and alert rules (provisioned JSON), Postgres datasource for the DWH views.
- Sampling and retention policy before production.
