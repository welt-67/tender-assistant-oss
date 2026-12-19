# 0014: Pre-fill forms from company documents and match evidence per requirement
Status: proposed (2026-12-17), needs owner review

Context: the owner wants every tender pre-filled so the expert only reviews and downloads, with agents telling them
which company documents and references fit (step 2 of the journey). The Musterfeld eval showed the gaps: library
turnover and references were not used by the checklist or the Referenzliste, USt-IdNr. and HRB were never read from
documents, proof names had to match literally (Unbedenklichkeitsbescheinigung vs Bescheinigung in Steuersachen) and
matching was too loose (a VdS recognition for fire alarms counted for sprinklers, an RWA reference for fire alarms).

Decision:
1. Company documents yield a `company` fact (Stammdaten). Forms use typed Stammdaten first and fill empty fields from
   documents, listing each pre-filled field with its source. Typed values always win.
2. A matcher (`internal/fit`) judges every candidate proof per requirement with a verdict, a reason and who decided.
   Code first (proof catalogue, validity, value, age, Brandschutz scope with negation), then one batched decision-model
   call per tender for pairs code cannot settle, cached in `fit_decisions` (migration 00004).
3. Decision-model answers are hints, not verdicts, until thresholds are calibrated on the golden set (ADR 0012 §3).
4. The Referenzliste lists the references that fit this tender, not all approved ones. Library reference letters count
   as shareable.
5. API: `ChecklistItem.candidates`, `FormDraft.prefilled`, `FormDraft.references`, `DocumentFactKind` `company`.

Consequences: on the Musterfeld fixture with the mock provider, checklist status accuracy goes from 52 % to 100 % and
complete forms from 0/3 to 3/3 with no Stammdaten typed. Stricter matching turns some former "ok" into "missing" or
"bitte prüfen" (by design). The scope vocabulary is Brandschutz-specific; other trades fall through to the decision
model and the expert. Spec: `docs/specs/prefill-and-evidence-matching.md`.
