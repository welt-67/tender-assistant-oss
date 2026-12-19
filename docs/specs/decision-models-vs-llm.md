---
name: Decision models vs LLM
description: When a step uses code, a decision model or a generative LLM call, per pipeline step, with costs
---
# Decision models vs LLM: which tool answers which question

Status: proposed (ADR 0012), 2026-12-17. Owner asked for the app to be "decisions native, the most
cost-effective way", using the generic term rather than a vendor's product name.

A **decision model** answers a closed question about an input with a typed result instead of writing text:
a probability for yes/no, one option out of a fixed list, or a level on an ordered scale. Other names for the same
idea are closed-set or zero-shot classification with calibrated probabilities. (It is not "System 2": that term
means slow, step-by-step reasoning, which is what the expensive generative models do.)

Our current provider is OpenAI, whose product for this is called the **Decisions API** (`POST /v1/decisions`,
model `gpt-6-luna`). [stated, [OpenAI guide](https://developers.openai.com/api/docs/guides/decisions)] Hosted and
local alternatives exist (e.g. Jev, Strands Decider) [stated by third parties]; the code only knows the generic
`Decider` interface. The three question types:

| Type | You give | You get |
|---|---|---|
| `predicate` | instructions | `probability` 0..1 |
| `choice` | 2–255 options (`value`, `description`) | `choice`, `confidence`, probability per option |
| `score` | 2–10 ordered levels | `score` (probability-weighted level index), `confidence`, probabilities |

Facts about the OpenAI provider that drive the design [stated unless marked]:
- Up to **400 questions per request** over one shared `input` (text, images, JSON). Refusals come per question.
- Only model: `gpt-6-luna`. **USD 0.10 per million input tokens, output not billed**; cache hits discounted
  (rate not published), prefix ≥ 1,024 tokens, implicit cache breakpoint at the end of the shared input;
  EU regional processing available (+10 % on newer models). Generally available since 2026-10-22
  [stated by third parties, e.g. [samcodeman](https://www.samcodeman.com/writing/openai-decisions-api-beta-vs-local-decision-models)].
- Latency about 130–220 ms p50 vs about 1.5 s for a Responses call [stated by independent beta tests, not by OpenAI].
- Accuracy on English intent benchmarks 79–90 %, a few points behind specialised decision models
  [stated by third parties]. **German tender text is untested** [unverified]: our golden set decides.
- No batch endpoint, no endpoint-specific rate limits and no version pinning are documented [unverified].

Our completion model for comparison: `gpt-6.1-terra`, USD 1 in / 5 out per million tokens (ADR 0010). A decision
over the same text is therefore **about 10x cheaper on input and free on output**, and one request can carry up
to 400 questions about the same page window for the price of reading it once.

## 1. The ladder: cheapest tool that can be right

Every question the product asks goes down this ladder and stops at the first rung that fits.

1. **Code** (SQL, regex, parsers, date and amount arithmetic). Use when the input is structured or a pattern has
   high precision: CPV/NUTS filters, deadline arithmetic, `DIN 14675` regex, quote-on-page check, money
   comparisons, form filling from vault fields. Free, deterministic, unit-testable. Never replace a reliable
   rule with a model.
2. **Decision model**. Use when the answer is **one of a set we know in advance** (yes/no, one of N categories,
   an ordered level) and finding it needs reading German text or a page image. Gating, routing, classification,
   verification, "which of these candidates", "same thing or not".
3. **LLM with Structured Outputs** (cheap model first, strong model only for deadlines and award/eligibility
   criteria, backlog 3.8). Use when the answer contains **values we cannot enumerate**: dates, amounts, names,
   verbatim quotes, page numbers, multi-field objects.
4. **LLM generation**. Drafts and summaries the user edits (tender summary, free-text form parts). Always marked as
   draft with sources.
5. **Human**. Anything that is a legal judgement or the final decision (ADR 0005, RDG). No rung above may answer
   "is the bidder excluded?" or "should you bid?".

Quick test for a new feature: *Can I write the full list of possible answers in the request?* Yes → decision model.
No → LLM. *Can a rule decide it with ≥ 99 % precision on our data?* Yes → code.

## 2. Rules for using decision models

- **D1 Recall-safe gates.** A decision that skips work (a page not sent to extraction, a notice not alerted) uses
  two thresholds from labelled data: below `T_skip` skip, above `T_sure` act, in between take the expensive path.
  `T_skip` is set so that on the golden set at most 1 % of pages with a gold deadline or mandatory criterion are
  skipped (backlog 4.3 needs ≥ 95 % recall overall). Until the golden set exists, gates only **order** work,
  they never skip it.
- **D2 Batch independent questions, split dependent ones.** All questions about one page window go in one request
  (≤ 400). A question that needs the answer of another goes in a second request.
- **D3 Input first, then questions.** The page window (or notice) is the shared `input`; questions carry no
  document text. Windows ≥ 1,024 tokens get `prompt_cache_key = sha256(document) + window` so later question sets
  on the same window hit the cache.
- **D4 Always an escape option.** Every `choice` has `other` (or `none`/`unclear`) with a description. `other`,
  low confidence and refusals become "bitte prüfen", never a silent no.
- **D5 Probabilities are our confidence.** Where a decision verifies a fact, its probability replaces the model's
  self-reported `confidence`. Thresholds are calibrated on labelled pairs (backlog 4.6) and stored with the
  question version.
- **D6 Questions about text, not about law.** Ask "Does this page state that a certificate per DIN 14675 must be
  submitted with the offer?", never "Must the bidder be excluded?". Wording stays prepare-only (ADR 0005).
- **D7 Versioned question sets.** Questions live in versioned files next to prompts (backlog 3.12), e.g.
  `gate_pages.v1`; the version is stored on every fact and usage event like `prompt_version`.
- **D8 Fallback, never failure.** If no decider is configured or the call fails after retries, the step takes the
  recall-safe path (send everything to the LLM, mark "unclear"). `llm.ErrNoDecider` exists for this.
- **D9 Same privacy as LLM calls.** Tenant data (vault, library, profile) only goes out with EU regional
  processing and zero data retention once signed (ADR 0004). Public notice text may go without tenant data.
- **D10 Metered like everything else.** `Gateway.Decide` uses the same budget guard, retries, OTLP span and
  `usage_events` row as `Gateway.Call` (output tokens 0). Tenant-independent work (classifying public notices)
  is billed to a platform tenant, not to a firm's EUR 100 budget.

## 3. Pipeline steps

`Today` is main on 2026-12-17. Backlog numbers refer to `docs/backlog.md`.

| # | Step | Code | Decision model | LLM | Today |
|---|---|---|---|---|---|
| 1 | Ingest: normalise notices | all of it | – | – | code |
| 2 | Dedup across sources (1.4) | buyer + deadline + title similarity | `predicate same_tender` only for pairs in the grey zone | – | not built |
| 3 | **Notice trade classification** | CPV prefix gives a first guess | one request per notice, one `predicate` per trade in our fixed taxonomy (Brandschutz, Hochbau, …); stored on the notice, **once for all tenants** | – | keywords |
| 4 | Match + alert per tenant (2.2) | SQL hard filters; profile trades ∩ notice trades; scoring | – (reuses step 3) | – | keywords + CPV |
| 5 | Proofs named in a notice (scan) | regex (DIN, VdS, PQ-VOB, Handwerksrolle) | `predicate` per catalogue proof the regex cannot catch (e.g. "Fachbetrieb nach WHG") | – | regex |
| 6 | **Document type routing** | file type; GAEB/XLSX to Go parsers | `choice` on first 2 pages + filename: Aufforderung, Bewerbungsbedingungen, Leistungsbeschreibung/LV, Vertragsbedingungen, Formblatt, Pläne, other | – | none (replaces the planned "section map, cheap LLM") |
| 7 | **Page-window gating** (with 3.9 chunking) | page windows (5 pages, 1 overlap) | one request per window, predicates `has_deadline`, `has_eligibility`, `has_award_criteria`, `has_required_form`, `has_contract_terms`, `has_contact` (D1 thresholds) | – | whole document to LLM |
| 8 | Value extraction (3.2) | – | – | Structured Outputs, only on gated windows and only with the schema parts whose predicate fired; strong model only for deadlines + criteria | whole document, all 14 kinds |
| 9 | Normalise + verify quote | dates to Europe/Berlin, euro amounts, quote on page | – | – | code |
| 10 | Requirement kind for open requirements (3.10) | – | `choice` over our kinds + `other` | – | dropped |
| 11 | **Mandatory + verification** | – | per fact: `predicate mandatory` and `predicate supported_by_quote` on its window (batched, D2) → confidence (D5) | – | LLM self-confidence |
| 12 | Merge/dedup facts (3.11) | cluster by kind + normalised value; conflicting values flagged | `predicate same_requirement` for grey-zone pairs | – | not built |
| 13 | Lot relevance | lot numbers by regex | `choice` over the tender's lots + `all` | – | not built |
| 14 | **Checklist evidence matching** (5.2) | dates, counts, amounts, exact/folded name match | when code finds nothing but candidates exist: `choice` over candidate certificates/references + `none` → "gefunden, bitte bestätigen" or "unklar" | – | substring match |
| 15 | Library document category (ADR 0011) | – | `choice` on first 2 pages: certificate, insurance, reference letter, turnover, past bid, other | then extraction with only that category's schema | one LLM call, all kinds |
| 16 | Similar past bids | score (CPV, terms, buyer) | `score` rerank of the top 5 (P2) | – | code |
| 17 | Form template + field mapping (6.1) | values always from vault fields | `choice` template (VHB/KVM Formblätter + other); for unknown forms one `choice` per field over vault field names + `leave_empty` | free-text parts as marked drafts | fixed templates |
| 18 | Tender summary | – | – | cheap model, with citations | not built |
| 19 | Assistant intent routing (AI-native UI) | – | `choice` over the UI's actions/tools | answer text | not built |
| 20 | Eval scorer (4.6) | deadlines exact | `predicate same_requirement` as judge, calibrated on labelled pairs | – | not built |

Steps in bold are where most money or quality is.

## 4. Cost model

All numbers are **[inference]** from list prices above and these assumptions, to be replaced by measurements from
`make eval` (4.7): a German tender page is about 600 tokens; a typical Bau tender has 120 pages; about a third of
page windows contain something we extract; question text is billed as input.

**One tender, 120 pages (72k tokens), 30 windows of 5 pages:**

| Design | Input | Output | Cost (USD) |
|---|---|---|---|
| LLM only, chunked (3.9): 30 × (3k text + 1.5k prompt) on `gpt-6.1-terra` | 135k × 1/M | 18k × 5/M | **≈ 0.23** |
| Decision-gated: gate 30 windows (30 × 3.6k on `gpt-6-luna`) | 108k × 0.10/M | free | 0.011 |
| + extract only ~11 gated windows on `gpt-6.1-terra`, smaller schema | 50k × 1/M | 7k × 5/M | 0.085 |
| + verification of ~60 facts (step 11), batched per window | ~40k × 0.10/M | free | 0.004 |
| **Decision-gated total** | | | **≈ 0.10** |

About 55 % cheaper per tender, and LV and plan pages are never read by the expensive model. Both are far below the
EUR 1.50 per tender target in backlog 3.8, so the gate is justified by recall and latency as much as by money:
fewer, smaller extraction calls also mean fewer truncated JSON answers.

**Alerts, 1,000 new NRW notices a day:**

| Design | Per day (USD) | Per month |
|---|---|---|
| LLM classifies each notice (800 in + 200 out on `gpt-6.1-terra`) | 1.80 | ≈ 54 |
| Decision model: one request per notice, ~10 trade predicates (~500 tokens) | 0.05 | **≈ 1.50** |
| Per-tenant LLM relevance (what we avoid): × number of firms | 1.80 × firms | grows with customers |

Classifying once per notice (step 3) and matching per tenant in SQL keeps alert cost flat as firms are added.

**Pilot budget check:** at about USD 0.10 per analysed tender, the EUR 100 pilot cap covers several hundred
tender analyses per firm; library documents cost cents.

## 5. Where the code is

- `internal/llm/decide.go`: `Gateway.Decide`, `Question`/`Answer` types, request validation against API limits,
  `ErrNoDecider`.
- `internal/llm/openai_decisions.go`: OpenAI provider (`POST /v1/decisions`).
- `internal/llm/mock_decider.go`: offline mock, recall-safe by design (predicate 0.5, middle score level).
- Config: `DECIDER_PROVIDER` (`openai` | `mock` | `off`, default follows `LLM_PROVIDER`), `DECIDER_MODEL`,
  `DECIDER_PRICE_IN_CENTS` (default 11 = USD 0.10 + 10 % EU, rounded up).

## 6. Rollout order

1. Seam in the gateway (this change). No step uses it yet.
2. Steps 6 + 7 together with chunking (3.9), measured on the first labelled tenders: recall with and without
   gate, cost per tender. Gate skips pages only after D1 holds.
3. Step 11 (verification → confidence), because it fixes "LLM self-confidence is not calibrated".
4. Step 3 (notice trades) with backlog 2.2, judged by pilot feedback.
5. Steps 14, 15, 17; the rest when the matching backlog item starts.

## 7. Open questions

- German quality of `gpt-6-luna` on our questions [unverified]; English instructions vs German (3.12).
- Cache discount rate, rate limits, batch support and model pinning are not published [unverified].
- Provider lock-in: the `Decider` interface keeps other decision models (hosted or local) a config change, as
  `openai-compatible` does for completions.
