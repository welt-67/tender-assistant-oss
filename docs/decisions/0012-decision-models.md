# 0012: Decision models first (typed answers before generated text)
Status: proposed (2026-12-17), needs owner review

Context: the owner asked for the app and the parsing to be "decisions native, the most cost-effective way", with a
spec on when to use decision models and when LLMs, in vendor-neutral terms. A decision model answers a closed
question with a typed result (probability, one of N options, ordered score) instead of text. Our provider OpenAI
(ADR 0010) sells this as the "Decisions API" (`POST /v1/decisions`, `gpt-6-luna`, GA 2026-10-22): USD 0.10 per
million input tokens, output not billed, up to 400 questions per request. Until now every model call in the app was
a generative call on the strong model, including work that only needs a yes/no or a category (which pages matter,
which document type, does this certificate match).

Decision:
1. Every model question goes down a ladder and stops at the first fit: **code → decision model → LLM with
   Structured Outputs → LLM generation → human** (legal judgement stays with the user, ADR 0005). The rules and the
   mapping of each pipeline step are in `docs/specs/decision-models-vs-llm.md`.
2. The LLM gateway gets a second, vendor-neutral entry point, `Gateway.Decide` (interface `Decider`), with the same
   budget guard, retries, tracing and metering as `Call`. Providers: `openai`, `mock` (offline, recall-safe), `off`;
   set by `DECIDER_PROVIDER`, default follows `LLM_PROVIDER`. Callers treat `ErrNoDecider` and failures as "take
   the recall-safe path".
3. Decisions that skip work (page gating, alert filtering) only skip once two thresholds are calibrated on the
   golden set and keep ≥ 99 % of gold-relevant pages; before that they only order work.
4. Public notices are classified once per notice (trade taxonomy), not once per tenant, and billed to the platform.
5. The planned "section map (cheap LLM)" in `data-flow.md` becomes decision-model document routing and page gating.

Consequences: estimated cost per 120-page tender drops from about USD 0.23 to about USD 0.10 and notice
classification from about USD 54 to about USD 1.50 a month [inference, spec section 4; to be measured by
`make eval`]. Decision answers need calibrated thresholds, so the golden set and the scorer (backlog 4.1, 4.6) gate
the rollout. Swapping to another decision model (hosted or local) is a new `Decider`, not a pipeline change. German
quality of `gpt-6-luna` is unverified.
