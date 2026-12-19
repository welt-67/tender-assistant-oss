---
name: Sidebar chat spec
description: The assistant chat in the sidebar and the agent harness behind it; read before building either
---
# Sidebar chat: ask the assistant about tenders and documents

Status: proposed, 2026-12-17. Harness: ADR 0013 (accepted, shared harness incubated as `pkg/agent`).
Built (PR 19): `pkg/agent`, `Gateway.Step` (OpenAI streaming + mock), chat API on `chat_events`, the first 6 tools,
the sidebar panel, `agent.tool` signals and `agent.turn` spans. Not built yet: the tools marked *later* in 2.3, eval set.

## 1. What the user gets
A chat panel on the right of every screen (bottom sheet on phones), opened with the "Assistent" button in the header
or `Ctrl/Cmd+K`. The user asks in German (or the UI language) and the assistant answers from the firm's own data:

- Across tenders: "Welche Abgaben sind diese Woche?", "Was ist noch offen bei Schule Musterstadt?",
  "Welche Ausschreibungen haben wir 2026 gewonnen?"
- In one tender: "Welche Referenzen passen zu Los 2?", "Brauchen wir eine Präqualifikation?",
  "Was steht zur Vertragsstrafe?"
- In documents: "Wo steht die Bindefrist?", "Fasse das Leistungsverzeichnis zusammen", questions about library
  documents (certificates, past bids).
- Small actions: "Markiere als abgegeben", "Übernimm diesen Nachweis in den Tresor". Each one asks for a click first.

Every answer that states a fact links its source (document, page, quote), like the rest of the app (UX principle 3).
The assistant does not give legal advice (ADR 0005); legal questions get the extracted text plus "bitte prüfen".

### Context
The panel knows where the user is. On a tender page the thread is pinned to that tender and the first tool calls
default to it; on the inbox or tender list it is a general thread. The header of the panel shows the scope
("Zu: Schule Musterstadt" or "Alle Ausschreibungen") and can be cleared.

### History
Threads are kept per user, server-side. The panel shows the current thread and a list of earlier threads (title,
date), newest first. "Neu" starts a new thread. The title is the first question, cut to 60 characters (code, no
model call). Threads are private to the user who wrote them; tenant admins see none of them in the PoC.

### Look and feel
Same language as the agent trail (UX §5): tool calls show as one-line steps ("Durchsucht 3 Dokumente…",
"Prüft Checkliste…") that collapse when the answer arrives. Answers stream token by token. Results that are objects
(a tender, a checklist item, a document page) render as small cards that open the real screen. Suggested first
questions appear on an empty thread, chosen by scope.

## 2. Architecture
```
web ChatPanel ──POST /chat/threads/{id}/messages (SSE)──▶ httpapi ──▶ chat handlers (internal/httpapi/chat.go)
                                                                         │ tools (tenant from ctx)
                                                                         ▼
                                                 pkg/agent loop ──▶ Model (adapter over llm.Gateway)
                                                     │  ▲                 │ metering, budget, tracing
                                                     ▼  │                 ▼
                                          Log (chat_events, PG)    provider: openai | mock
                                          Sink ──▶ SSE + signals
```

### 2.1 `pkg/agent` (shared harness, MIT on extraction)
No imports from `internal/`. Products plug in through interfaces:

| Interface | Job | tender-assistant implementation |
|---|---|---|
| `Model` | one step: thread + tool specs in, text and/or tool calls out, streamed | adapter over `llm.Gateway.Step` |
| `Tool` | name, JSON schema, `Mutates bool`, `Run(ctx, args) (Result, error)` | `internal/chat/tools` |
| `Log` | append and load the thread's events | `chat_events`, Postgres, RLS |
| `Summarizer` | turn old history into one summary | cheap model via `Gateway.Call` |
| `Sink` | live text deltas, tool start/end, every durable event | SSE writer |
| `Middleware` | wrap every tool call | truncation (8 KB), signals, metrics |

A thread is an append-only event log (ADR 0013): `turn.start`, `user.message`, `assistant.message` (text, tool calls,
usage), `tool.result`, `approval.asked`, `approval.decided`, `compaction.summary`, `turn.end` (outcome). The model
history is derived from the log; a pending approval is an `approval.asked` without `approval.decided`, so there is
no separate pending table. API: `New(cfg, log, sink)`, `Send(ctx, text)`, `Decide(ctx, callID, approved)`,
`Pending(ctx)`; each returns an `Outcome` (done, needs_approval, step_limit, deadline, budget_exceeded, failed,
cancelled).

Loop (taken from recipe-generator ADR 0002, proven there):
- Max 6 model steps per user message, 90 s wall-clock deadline, budget check before every step.
- Read tools of one step run in parallel; a mutating call pauses the turn with `approval.asked` and the turn
  continues on `Decide`. A decline, or a new user message instead of a click, goes back to the model as a tool result.
- A tool call left without result (crash, deploy) gets an "interrupted" result before the next turn.
- Tool errors go back to the model as short authored messages, never `err.Error()`. Unknown tool or bad arguments
  count as a tool error, not a crash.
- Tool results are JSON, capped at 8 KB each; longer results are truncated with a `truncated: true` flag and a hint
  to narrow the query.
- History: when the derived history passes 40 messages, everything before the last 30 (cut at a user message) is
  summarized into a `compaction.summary` event; earlier events stay in the log for audit.
- Cancellation: closing the panel or a new message cancels the running turn through the request context.

### 2.2 Gateway change (`internal/llm`)
`Gateway.Call` stays for pipeline steps. New `Gateway.Step(ctx, tx, tenantID, tenderID, StepRequest)` with
messages, tool specs and a stream callback; same budget guard, retries (only before the first streamed token),
tracing, metering (`task = chat.step`) as `Call`. `Provider` gains an optional `Stepper` interface; `OpenAICompatible`
implements it with Chat Completions `tools` + `stream: true`; `Mock` implements it with rules (keyword → tool call),
so tests and `make eval` run offline. Router (later): a decision-model choice question (ADR 0012) picks the tool subset and
whether the cheap model is enough (`LLM_CHAT_MODEL`, `LLM_CHAT_CHEAP_MODEL`); any decider failure uses the full set
and the default model.

### 2.3 Tools (first set)
Tenant and user always from the request context. IDs in arguments are looked up inside the tenant's RLS
transaction, so another tenant's ID is "not found". All read tools are code (SQL), no model calls inside, except
`summarize_document`. Built: the first five read tools and `set_tender_status`; the others are *later*.

| Tool | Args | Returns | Backed by |
|---|---|---|---|
| `list_tenders` | `status?` (preparing, submitted, won, lost, any), `due_within_days?`, `query?` | id, title, buyer, deadline, status, readiness | `GET /tenders` query |
| `get_tender` | `tender_id` | header, key facts with sources, open review items | tender + facts |
| `get_checklist` | `tender_id` | items, state, evidence, fit candidates | checklist API (+ `fit` candidates once built) |
| `search_documents` | `query`, `tender_id?`, `library?` | top 8 page hits: document, page, snippet | Postgres full text, see 2.4 |
| `read_page` | `document_id`, `page` | page text (capped) | `documents.pages` |
| `summarize_document` (later) | `document_id` | summary with page refs | `Gateway.Call`, cached per document hash + prompt version |
| `find_similar_bids` (later) | `tender_id` | past bids with reasons | `internal/similar` |
| `list_alerts` (later) | `since_days?` | new matching notices | alerts |
| `get_vault` (later) | `kind` (company, certificates, references) | entries with validity | vault |
| `set_tender_status` (mutates) | `tender_id`, `status` | updated tender | `PUT /tenders/{id}/status` |
| `adopt_fact` (mutates, later) | `fact_id` | vault entry | `POST /documents/facts/{id}/adopt` |

No tool sends anything outside the app, deletes data, or submits a bid (prepare-only, ADR 0005).

### 2.4 Document search
Query-time Postgres full text over `documents.pages` (`to_tsvector('german', …)`), words joined with OR and ranked
by `ts_rank`, snippet by `ts_headline`, top 8 pages. No new table or index for the PoC: tenders have a few hundred
pages. Add a `document_pages` table with a stored `tsvector` and GIN index when a search gets slow, and embeddings
(pgvector) only if the eval questions show full text misses answers.

### 2.5 Data
```sql
CREATE TABLE chat_threads (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_subject text NOT NULL,
    tender_id uuid REFERENCES tenders(id) ON DELETE SET NULL,
    title text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE chat_events (
    tenant_id uuid NOT NULL,
    thread_id uuid NOT NULL REFERENCES chat_threads(id) ON DELETE CASCADE,
    seq bigint NOT NULL,
    kind text NOT NULL,
    turn int NOT NULL,
    at timestamptz NOT NULL DEFAULT now(),
    body jsonb NOT NULL,
    PRIMARY KEY (thread_id, seq)
);
```
RLS on both by `tenant_id`; threads and events also filtered by the login subject in the service. Deleting a thread
deletes its events (user action "Chat löschen"). Retention: threads untouched for 180 days are deleted by the worker
[inference: pick with the legal review, backlog open item].

### 2.6 API (contract-first, `api/openapi.yaml`)
- `GET /chat/threads` → list (id, title, tenderId, updatedAt)
- `POST /chat/threads` `{tenderId?}` → thread
- `GET /chat/threads/{id}` → thread + messages derived from its events, plus a pending approval if any
- `DELETE /chat/threads/{id}`
- `POST /chat/threads/{id}/messages` `{text}` → `text/event-stream`: `text {text}`, `tool_start {tool}`,
  `tool_end {tool, ok}`, `approval {callId, tool, args}`, `done {outcome}`, `error {code}` (i18n message key, never
  raw text). Tool labels and approval questions are rendered by the client catalog (`chat.tool.*`, `chat.approve.*`).
  Cards for tenders and pages are *later*.
- `POST /chat/threads/{id}/approvals/{callId}` `{approve: bool}` → continues the turn as SSE

### 2.7 Signals and metering
Each turn emits `chat.turn` (started/done/failed, data: steps, tools used, model, tokens, cost_cents) and each tool
call `chat.tool` with actor `assistant`. Message text is not copied into signals (signals.md rule). Cost lands in
`usage_events` through the gateway like every other call and counts against the tenant's cap; a turn over budget ends
with `error.budget_exceeded`.

## 3. Prompt
`chat_system.v1`: role (assistant for a German Bau/Brandschutz firm preparing bids), answer only from tool results,
cite document + page for every fact, say "nicht gefunden" instead of guessing, no legal advice, ask before any
change, answer in the UI language, short answers. Scope (current tender, today's date, user's name) is added as a
second system message.

## 4. Tests and eval
- `pkg/agent`: loop with a scripted fake `Model`: step cap, deadline, budget stop, parallel read tools, approval park
  and resume, rejection, tool error path, compaction, cancellation.
- Tools: each against Postgres with two tenants; another tenant's IDs return not found.
- e2e (mock provider): "Welche Abgaben sind diese Woche?" calls `list_tenders` and renders cards;
  "Markiere als abgegeben" parks and only changes status after approval.
- `make eval`: 20 chat questions on the Musterfeld fixtures with expected tool and expected source page; report tool
  accuracy, cited-source accuracy and cost per answer on the real provider.

## 5. Build order
1. `pkg/agent` + fake model tests (done). 2. `Gateway.Step` (OpenAI + mock). 3. Tables, `document_pages`, read tools.
4. API + SSE. 5. Web `ChatPanel` (thread list, stream, steps, cards). 6. Mutating tools + approval. 7. Eval set.
Backlog items to add: 5.1–5.7 in `docs/backlog.md` after the owner accepts ADR 0013.

## 6. Open
- Whether admins may read other users' threads (default no).
- Retention period (with legal review).
- Later: voice input on phones, a Teams channel (owner wants it later), chat started from an alert.
