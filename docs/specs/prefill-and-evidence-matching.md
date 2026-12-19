# Pre-fill and evidence matching (step 2 of the tender journey)

Status: proposed (2026-12-17), ADR 0014. Owner goal: "everything is pre-filled and the expert just needs to review
and download". Step 2 (add documents, extract) must tell the user which company documents and references fit each
requirement of the tender.

## What happens now

1. **Company documents** (library) are read once by `extract_company_facts.v2`. New kind `company`: name, legal form,
   address, register court + number, USt-IdNr., tax number, employees, contact. Turnover facts already existed and
   are now used.
2. **Tender documents** are read by `extract_facts` as before; requirements are stored.
3. **Matcher** (`internal/fit`, wired in `internal/checklist`) runs inside the tender job (`stage.match`) and again
   for every tender in preparation when a library document finishes. For each requirement it looks at every
   certificate, insurance and reference from the vault and the library and gives each a verdict:
   `fits`, `does_not_fit` or `needs_review`, with a reason and who decided (`rule` or `decision_model`).
4. **Checklist** shows the verdicts as `candidates` per item. An item is `unclear` (review queue) when no candidate
   surely fits but some might.
5. **Forms**: the Eigenerklärung takes typed Stammdaten first and fills every empty field from company documents
   (`FormDraft.prefilled` lists each field with its source page). Library turnover fills the turnover table. The
   Referenzliste holds the references that fit this tender's reference requirement (`FormDraft.references`); without a
   reference requirement, the five newest shareable references.

## Matching ladder (ADR 0012)

| Step | Who | What |
|---|---|---|
| Proof kind | code | Canonical proof catalogue (`fit.Canonical`): Finanzamt = Bescheinigung in Steuersachen, Krankenkasse/Sozialversicherung, Berufsgenossenschaft, Handwerksrolle = Verzeichnis zulassungsfreier Handwerke, Handelsregister, PQ-VOB, VdS, Betriebshaftpflicht, DIN norms by number. Unknown names fall back to "one contains the other". |
| Validity, value, age | code | Expired, valid until before the deadline, below minimum value, older than N years: rejected with the reason. Unknown value or date, or a proof read with low confidence: open for review, never dropped. The same proof read twice from one document counts once. |
| Scope | code | Brandschutz scope words (`fit.Scopes`): Brandmelde/BMA/DIN 14675, Sprinkler, RWA/Rauch- und Wärmeabzug, Sprachalarm, Gaslösch, Feuerlöscher. Words after a negation ("gilt nicht für Sprinkleranlagen", "keine Sprinkleranlagen") do not count. Same scope = fits, disjoint = does not fit, requirement has a scope but the evidence names none = open. Only scoped proofs (VdS, references, unknown certificates) are scope-checked; norms and tax/social proofs are not. |
| Open pairs | decision model | One `Gateway.Decide` call per tender, one predicate question per open pair (`evidence_fit.v1`, ≤ 400), answers cached in `fit_decisions`. |
| Final word | expert | Until the thresholds are calibrated on the golden set (`fit.DecisionsCalibrated = false`), a decision-model answer is a hint ("passt wahrscheinlich, 92 %, bitte bestätigen"), never a verdict. After calibration ≥ 0.8 fits and ≤ 0.2 does not fit. |

No agent loop: the matcher is a bounded pipeline step with fixed cost (at most one decision-model call per tender).
When the shared agent harness (ADR 0013, sidebar chat) lands, an agent reuses it as a tool (`checklist.Match`,
`candidates` in the checklist API) instead of re-deriving matches in a loop.

## Review left for the expert

The E2E eval lists it per tender: unsure tender facts, `unclear` requirements, open document/requirement pairs, and
the fields filled from documents to glance over. Gaps (`missing`) are real facts about the firm, not work for the
expert.

## Verification

`make eval` (Musterfeld fixture) no longer types any Stammdaten. It checks that requested forms have no empty field,
that the Eigenerklärung DOCX contains name, USt-IdNr., HRB and the latest turnover from the documents, and that the
Referenzliste of tender 001 (the only one that asks for it) lists only the fire alarm references, not the RWA one or
the one older than 5 years. Score `ready_for_review` = forms complete and every checklist status
right.

## Open

- Scope vocabulary covers Brandschutz only; Hochbau trades need their own words or the decision model.
- Calibrate `FitAbove` / `RejectBelow` on golden-set pairs (backlog 4.6) before trusting decision-model verdicts.
- Library references are treated as shareable (they are letters the client wrote for that purpose); contacts stay
  hidden unless typed in the vault.
- The Stammdaten page still shows only typed values; documents fill the forms, not the page.
