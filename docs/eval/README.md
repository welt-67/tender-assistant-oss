# Flow evaluation with a fictional Brandschutz firm

Goal: check the whole flow (inbox → company documents → tender analysis → checklist → forms) on a realistic but
**entirely fictional** firm, scored automatically, so an agent can run it unattended and a person can click through
the same data for a qualitative check. This complements backlog item 4.1/4.2 (the golden set of 30 **real** tenders);
it does not replace it.

## What is in the set

`fixtures/eval/brandschutz/` (templates; dates are relative so the set never goes stale):

| Part | Content |
|---|---|
| `company.json` | *Musterfeld Brandschutztechnik GmbH* (fiktiv), 23 staff, BMA/RWA/Sprachalarm, **no sprinklers**. Steuernummer, USt-IdNr. (check digit valid), HRB and Betriebsnummer have a valid format but belong to no real entity. Search profile (CPV, NRW, keywords). |
| `templates/library/` | 15 company documents: Handwerksrolle, DIN 14675 certificate (current + an expired predecessor), VdS recognition for BMA only, Unbedenklichkeitsbescheinigungen Finanzamt / Krankenkasse / Berufsgenossenschaft, liability insurance (5 Mio. personal/property, 0.5 Mio. financial loss), Handelsregisterauszug, Stammdatenblatt with turnover, 4 reference letters (one too small, one too old), 1 earlier offer. |
| `templates/tenders/` | 3 tenders: BMA new build (PDF, 4 pages, strict eligibility), sprinkler system (DOCX, firm is not qualified), RWA maintenance (PDF, unusual wording: "Schlusstermin für den Eingang der Angebote"). |
| `notices/` | 8 notices: 4 relevant, 4 traps (Bavaria, Rohbau mentioning Brandschutz, cleaning, expired). |
| `expected.json` | Ground truth: alerts, document categories and facts, every tender fact (deadlines and mandatory criteria marked `critical`), expected checklist status with the reason. |

Every generated page carries "MUSTER – fiktives Testdokument" and a diagonal MUSTER mark. Nothing in the set can pass
as a real certificate. Built-in traps, each answered in `expected.json`:

- The Finanzamt certificate expires 30 days from today: **expiring** for the BMA tender (deadline +35), **ok** for RWA (+21).
- The expired DIN 14675 certificate must not hide the current one.
- The VdS recognition covers fire alarm systems, not sprinklers → sprinkler tender must show it **missing**.
- Only 2 of 4 references satisfy "3 references, ≥ 100.000 EUR, last 5 years" → **missing**.
- Insurance letter has two sums (5 Mio. and 0.5 Mio.); the requirement is about the 5 Mio. one.
- Krankenkasse and Berufsgenossenschaft certificates are different proofs from the Finanzamt one.

## Run it unattended (agent or CI)

```sh
pip install -r sidecar/requirements-dev.txt   # reportlab + python-docx for the generator
docker compose up -d postgres sidecar          # or a local Postgres + `uvicorn app.main:app --port 8001` in sidecar/
make eval                                      # mock LLM
LLM_PROVIDER=openai make eval                  # real model, key from OPENAI_API_KEY (.env)
```

`make eval` renders the files into `build/eval/brandschutz/` (dated today), wipes and migrates `EVAL_DATABASE_URL`
(default: the `tender_test` database), runs API + worker in-process and writes `build/eval/reports/<time>/report.md`
and `results.json`. Without the sidecar it falls back to the `.txt` files and says that PDF/DOCX parsing was not
tested. `go run ./cmd/evalflow -min-critical-recall 0.95` exits 1 below the PoC goal, for CI later.

**On GitHub with the real model**: add the repository secret `OPENAI_API_KEY`, then start it by hand with *Run
workflow* on the `eval` workflow in the Actions tab and pick the branch to test. It never runs on its own, because
each run spends OpenAI tokens. From the command line: `gh workflow run eval.yml --ref <branch>`. The report appears
in the job summary and as the `eval-report` artifact.

Scores in the report:

| Score | Meaning |
|---|---|
| Deadlines + mandatory criteria found | the PoC success criterion (goal ≥ 95 %) |
| All expected tender facts found / precision | completeness and noise of the summary |
| Facts whose quote is on the cited page | provenance; anything below 100 % is a bug |
| Checklist items / overall verdict | does the firm get the right ok / missing / expiring per requirement |
| Tenders where the expert only reviews | forms complete and every checklist status right; the report lists what is left to review per tender |
| Forms complete | no Stammdaten are typed: requested forms have no empty field, the Eigenerklärung DOCX holds name, USt-IdNr., HRB and turnover from the documents, the Referenzliste holds exactly the fitting references |
| Alerts, library category, library facts | inbox filter and reading of company documents |

## Click through it yourself (qualitative check, about 20 minutes)

```sh
make reset     # deletes local data
make eval-up   # stack without the demo firm, loads Musterfeld as the "demo" tenant, prints the scores
```

Open http://localhost:8090. Everything the runner did is visible in the UI; walk through it as the firm would:

1. **Eingang**: four alerts. Would a Brandschutz firm want exactly these? Are the fit reasons understandable?
   Does the BMA alert point to the earlier Feuerwehrhaus offer and the DIN 14675 certificate?
2. **Dokumente**: 15 documents. Open each category. Are the read values right (validity dates, insurance sum,
   reference values)? Which ones would you have to correct, and how hard is that?
3. **Tender BMA Gesamtschule** → *Zusammenfassung*: compare with `build/eval/brandschutz/tenders/EVAL-BS-2027-001/Vergabeunterlagen.pdf`.
   Click every source chip. Is anything missing that you would need before deciding to bid?
4. *Anforderungen*: does the checklist say what a Kalkulator would say (references missing, Finanzamt expiring)?
   Are the explanations and suggested fixes useful?
5. *Formulare*: download Eigenerklärung and Referenzliste. Would you send them after a review, or rewrite them?
6. Repeat 3–5 for the sprinkler tender (should end in "not qualified") and the RWA tender (should be ready).

Note per step: correct? (yes / partly / no), time needed, what was confusing. `results.json` holds the raw data.

## Pre-fill and evidence matching (PR 20, OpenAI, 2026-12-17)

No Stammdaten typed; forms and Referenzliste checked in the DOCX. Five runs on the PR, about 5 ct each; runs 1–4
found bugs that were fixed before the next run.

| Score | Before (runs above) | Run 3 | Run 5 (final code) |
|---|---|---|---|
| Tenders where the expert only reviews | – | 3/3 | 2/3 |
| Forms complete (no typing) | 0/3 | 3/3 | 3/3 |
| Checklist items right | 71–76 % | 100 % | 95 % |
| Deadlines + mandatory criteria | 79–86 % | 83 % | 86 % |

- The remaining misses are tender extraction, not matching: deadlines in the one-page DOCX and the RWA tender, the
  optional PQ-VOB line, "mindestens eine Referenz" (backlog 3.2, 3.9, 4.7).
- Fixed on the way: "Bescheinigung in Steuersachen (Unbedenklichkeitsbescheinigung)" now matches the Finanzamt
  requirement; proofs read with low confidence or without a date go to review instead of vanishing; the same letter
  read twice counts once.

## First runs with OpenAI (gpt-6.1-terra, GitHub Actions, 2026-12-17)

Report: [`baseline-openai-2026-12-17.md`](baseline-openai-2026-12-17.md). Two runs, about 5.5 ct each, 2 minutes.

| Score | Run 1 | Run 2 (scorer fixed) |
|---|---|---|
| Deadlines + mandatory criteria | 79 % | 86 % (goal 95 %) |
| Quotes on cited page | 98 % | 100 % |
| Checklist items right | 71 % | 76 % |
| Library facts right | 69 % | 81 % |

- The model handles unusual wording ("Schlusstermin für den Eingang der Angebote") and the strict VdS/sprinkler and
  reference checks that the mock got wrong.
- It still drops facts, and **which** ones changes between runs: run 1 missed the Finanzamt and Krankenkasse proofs
  in the BMA tender, run 2 missed the Rückfrage- and Bindefrist in the one-page sprinkler DOCX. Single-pass
  extraction is not stable enough for 95 %; report averages over several runs (backlog 4.7) and look at
  section-first extraction (3.2).
- Run 1 cited a quote that was not on the page (the provenance check caught it).
- Free-text proof names break matching: the library reads "Bescheinigung in Steuersachen (Unbedenklichkeitsbescheinigung)",
  the tender asks for "Unbedenklichkeitsbescheinigung des Finanzamtes", the checklist says **missing**. Needs a
  canonical proof list in both prompts or a decision-model judge.

## First run (mock provider, PDF/DOCX via sidecar, 2026-12-17)

Full report: [`baseline-mock-2026-12-17.md`](baseline-mock-2026-12-17.md). The mock is keyword rules, so its
extraction numbers say little about a real model; the **app-side** findings hold for any model:

| Finding | Where | Kind |
|---|---|---|
| Turnover read from documents is ignored by the checklist (only vault turnover counts) → "turnover missing" everywhere, Eigenerklärung lacks turnover | `checklist.evalTurnover`, forms | app gap |
| References found in documents are not "approved for sharing", so the Referenzliste stays empty until each is adopted | forms / library | app gap (UX decision) |
| USt-IdNr., Steuernummer, HRB in documents are not read into the Stammdaten; the user must type them | library | app gap |
| Different Unbedenklichkeitsbescheinigungen collapse into "Finanzamt"; the latest validity then hides the expiring Finanzamt one | mock + checklist type matching | mock + matching |
| Any "VdS" recognition satisfies a sprinkler VdS requirement; any Brandschutz reference satisfies "sprinkler references" | checklist matching | app gap |
| Reference value and years are not checked against "≥ 100.000 EUR, last 5 years" when the PDF wraps the sentence | mock line rules + PDF wrapping | mock |
| Insurance with two sums: the last one (0.5 Mio.) wins → insurance "missing" | mock | mock |
| Unusual wording ("Schlusstermin…", "Fragen … bis spätestens", "mindestens eine Referenz") is missed | mock | mock; recheck with OpenAI |
