# 0013: Agent harness for the sidebar chat (and later agents)
Status: accepted (2026-12-17, owner chose option 2b and asked to borrow deepseek-harness ideas, no overengineering)

## Context
The owner wants a chat assistant in the sidebar: talk about open, in-progress and closed tenders, ask questions about
documents, keep chat history, call tools ("which deadlines are this week?", "which references fit lot 2?",
"mark this tender as submitted"). This is the first tool-calling loop in the app. Until now every model call is one
request through `llm.Gateway.Call` (text in, text or JSON out) or `Gateway.Decide`. The parallel pre-fill work
(`internal/fit`) is a bounded pipeline step without tool calling, so it does not need a harness now; the chat can call
`fit.Run` and the checklist API as tools.

Fixed constraints: Go modular monolith (ADR 0002), every model call through the gateway with budget guard, metering
and tracing (ADR 0004), tenant isolation through Postgres RLS (ADR 0006), decision models before LLMs (ADR 0012),
every step emits signals (`docs/specs/signals.md`), AGPL for this product, MIT for shared libraries, OpenAI as
provider for now (ADR 0010), vendor-neutral seams.

## What a harness has to do here
1. Bounded loop: send thread + tool definitions, run the tool calls, append results, repeat until prose. Caps on
   iterations, wall-clock deadline, budget re-check per iteration.
2. Server-held threads in Postgres (per tenant, per user), history compaction when long.
3. Tool registry with JSON schemas; tenant and user always from the request context, never from tool arguments.
4. Confirmation boundary: write tools (change tender status, adopt a fact) pause for a user click.
5. Streaming to the web client (SSE): tokens, tool start/end, cards, done, error codes.
6. Provider seam: tool calls and streaming added to `llm.Provider`, mock provider for offline tests and `make eval`.

## Options

### 1. Self-written, inside this repo only
A package `internal/agent` that imports `internal/llm`, `internal/storage` and the signals writer directly.
- [inference] Fastest to first chat (about 1,000 lines of Go plus tests, similar to recipe-generator's loop).
- Fits every constraint above by construction: RLS transaction, gateway metering, signals, i18n error codes.
- Not reusable: the next project copies it, as recipe-generator's loop would have been copied here.

### 2. New shared agent harness, reused across projects
A new MIT Go module (for example `welt-67/agent-harness`), modelled on recipe-generator.
- [stated] recipe-generator (`ili16/recipe-generator`, ADR 0002 there, `internal/service/chat.go`, about 1,000
  lines) already has the shape we want: one `POST /api/v1/chat` SSE endpoint, server-held threads
  (`conversations`, `conversation_messages`), 6 iterations, 4 minute deadline, budget check between iterations,
  40-message cap with summary compaction, a cheap router that picks model and tool subset, approval for mutating
  tools, tool errors returned to the model as authored messages.
- [stated] It is not a library: the loop lives in `package service`, uses `openai-go` types directly
  (`openai.ChatCompletionMessageToolCall`), keeps anonymous threads in memory, and is tied to recipe drafts. Reuse
  means extracting it, not importing it.
- A shared module needs its own interfaces for provider, thread store, tool, approval and event sink, so each
  product keeps its own gateway, tenancy and storage. Cost: a second repo, versioning, cross-repo PRs while the API
  still moves, and two products to keep green on every harness change.

### 2b. Shared harness, incubated here first (variant of 2)
Same interfaces as option 2, written as `pkg/agent` in this repo with no imports from `internal/`. Products plug in
via interfaces (`Model`, `ThreadStore`, `Tool`, `Approver`, `Sink`). Moved to its own MIT repo when recipe-generator
is the second user, with the API learned from two real products instead of guessed.
- Same speed as option 1 plus a little interface discipline.
- Licence: code written for this AGPL repo can be relicensed MIT by the owner at extraction (sole author).

### 3. deepseek-harness (`deepseek-ai/deepseek-harness`)
- [stated] Exists, MIT licence, TypeScript on Node 24+ with a Python SDK, pnpm monorepo with 55 package groups,
  version 0.3.0-rc.4, no GitHub releases, last commit 2026-12-17. README: "Developer preview. THERE WILL BE
  COMPATIBILITY-BREAKING CHANGES."
- [stated] It is a local coding-agent runtime (shell, file system, sandbox, browser, LSP, MCP, sub-agents), started
  as a subprocess and driven over stdio JSON-RPC (`@deepseek-ai/dsh-sdk-client`). Sessions persist to JSONL or SQLite
  in a `dshHome` directory. `SAFETY.md`: "has not undergone a security audit and must not be treated as secure or
  production-ready".
- [stated] Providers: DeepSeek natively; OpenAI and OpenAI-compatible gateways through the `llm-pi-ai` adapter.
- [inference] Poor fit for a multi-tenant Go web service: a Node process per conversation or a shared runtime
  outside our RLS and gateway, a second metering path that bypasses ADR 0004, a second language in the backend, and
  the shell/file tools we do not want near tenant data would have to be switched off. Licence is compatible with
  AGPL (MIT), so licence is not the blocker.

## Comparison
| | 1 own, in repo | 2 shared repo now | 2b shared, incubated here | 3 deepseek-harness |
|---|---|---|---|---|
| Time to first chat | fastest | slowest | fast | slow (integration + sandboxing) |
| Fits Go, RLS, gateway, signals | yes | yes, via interfaces | yes, via interfaces | no, parallel runtime |
| Reuse in other projects | copy | yes | yes, after extraction | yes, but as a service |
| Maturity risk | ours | ours | ours | developer preview, breaking changes |
| Licence | AGPL | MIT | AGPL now, MIT on extraction | MIT |

## Recommendation
Option 2b. It is as fast as option 1, keeps every product constraint, and gives the shared harness the owner wants
without designing a library API from one user. Extract to `welt-67/agent-harness` when recipe-generator adopts it.
Do not use deepseek-harness for the product; it may be useful later as a developer tool, not as a runtime.

## Decision
Option 2b: `pkg/agent`, standard library only, no imports from `internal/`. Spec: `docs/specs/chat.md`.

Borrowed from deepseek-harness, because they keep the harness small and the history honest:
- **Event log is the source of truth** ("model-visible means logged"): a thread is an append-only list of events
  (`turn.start`, `user.message`, `assistant.message`, `tool.result`, `approval.asked`, `approval.decided`,
  `compaction.summary`, `turn.end`). The model history is derived from it, so replay, audit and the UI trail read the
  same rows. One `Log` interface (`Append`, `Load`); Postgres in the product, memory in tests.
- **Turn and step**: a step is one model request plus its tool calls; a turn is the steps for one user message.
- **Interrupted calls are repaired**: a tool call with no result (crash, deploy) gets an "interrupted" result before
  the next turn, so the provider never sees a dangling call.
- **Approval fails closed**: a mutating tool runs only after `approval.decided` with yes; a decline or a new user
  message instead becomes a tool result the model sees.
- **Compaction is an event** that records the summary and the last sequence number it covers; nothing is deleted.
- **Tool middleware** (their pre/execute/post waterfall, reduced to one `Middleware func(Exec) Exec`): truncation,
  signals, metrics wrap tool calls without touching the loop.
- **Tool metadata stays off the wire**: `Mutates`, `Timeout`, `Label` live next to the schema but are never sent to
  the model.

Left out: plugin framework (Cordis), profiles and bundles, sandbox, shell and file tools, sub-agents, MCP, skills,
session format migrations, JSON-RPC subprocess SDK, desktop app. None is needed for a chat over our own data.
