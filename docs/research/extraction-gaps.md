---
name: Extraction gaps
description: Where the PoC's LLM requirement extraction falls short of the 95 % recall target, and the method to close it
---
# Extraction gaps and evaluation method (2026-12-17)

## Method [inference]
- Extract every candidate requirement first, then filter per firm in a separate step; experts skip "obvious"
  requirements and disagree on what counts, so a closed list loses recall.
- Chunk long documents (start: 5-page windows, 1 page overlap), then cluster and deduplicate per cluster with a strong
  model or rules.
- Small, well-labelled eval set first; repeat each config 5+ times and report mean ± sd; match free-text requirements
  to labels with a calibrated similarity threshold; unit-test the scorer with known errors; keep a hold-out set.
- Run most experiments on a cheap model and confirm on the strong one; re-run the eval whenever a new model ships.

## Gaps [inference, from main at 8a72155]
1. **No chunking.** `extract.Document` sends a whole document in one call. A 50–500 page Vergabeunterlage will lose
   pages, hit output limits or truncate JSON, and one bad response fails the whole document. The planned
   section-first design (backlog 3.2) is untested; a plain page window with overlap is the baseline to beat.
2. **Closed schema drops requirements.** `ValidateKinds` silently drops any fact whose kind is not one of 14 kinds.
   Mandatory criteria outside that list (Tariftreue/Mindestlohn, Nachunternehmererklärung, Ortsbesichtigung,
   Muster, Formblätter not named in the list) can never be found, so "≥95 % recall on mandatory criteria" is not
   reachable by construction. Needs a candidate-first step with an open `other_requirement` kind.
3. **No dedup/merge.** Same deadline or criterion appears in several files of one tender (Aufforderung, Bewerbungs-
   bedingungen, Formblatt) and, after chunking, in overlapping chunks. Nothing merges them.
4. **"Mandatory criterion" is not defined for labelling.** The golden set (4.1) has no labelling guideline and no
   second annotator, so the 95 % target measures against one person's opinion.
5. **The scorer is unspecified.** 4.2 says "recall per field" but not how a free-text requirement is matched to a
   label, and the scorer itself has no tests.
6. **Single-run numbers.** Reasoning models reject temperature (`openai.go`), so output varies run to run. One run
   per tender can over- or under-state recall by several points.
7. **Model chosen without our data.** OpenAI `gpt-6.1-terra` is the owner's "for now" choice (ADR 0010); no model
   or prompt comparison on tender documents exists. Model choice is usually the biggest lever on recall.
8. **Prompt basics untested.** No few-shot examples; German-only prompt; no check of prompt language or length.
9. **Report too narrow.** Planned report covers recall/precision only; it also needs latency, cost per tender,
   variance and completion failures (invalid JSON, truncated output, refusals).
10. **No way for non-engineers to inspect results.** Prompts are Go constants; there is no view that compares two
   configs on the same tender with hits and misses highlighted in the source.
11. **No hold-out.** Iterating prompts on all 30 golden tenders overfits them.
12. **Waiting for 30 tenders.** Two or three well-labelled tenders are enough to start iterating now.

Already right: page + quote provenance with quote verification (`Validate`), "bitte prüfen" for unverified quotes,
model behind a gateway, eval-driven 95 % target, recall over precision in the product framing.


Backlog items added: 3.9–3.12 and 4.5–4.10 in `docs/backlog.md`.
