# Flow evaluation: Musterfeld Brandschutztechnik GmbH (MUSTER, fiktiv)

Run 2026-12-17 22:07 · duration 2m9s · model `gpt-6.1-terra` · documents as pdf · documents generated for 2026-12-17 · cost 5.48 ct (18 LLM calls, 10840 in / 8800 out tokens)

## Scores

| Check | Result | Note |
|---|---|---|
| Deadlines + mandatory criteria found | 86 % (25/29) ❌ | Goal ≥ 95 % (PoC success criterion) |
| All expected tender facts found | 87 % (39/45) | Includes award criteria, penalties, warranty |
| Extracted tender facts that match the truth | 98 % (39/40) | Low = noise or wrong values |
| Facts whose quote is on the cited page | 100 % (56/56) | Must be 100 % |
| Checklist items with the right status | 76 % (16/21) | ok / missing / expiring per requirement |
| Tenders with the right overall verdict | 67 % (2/3) | ready / gaps |
| Tenders whose requested forms have no empty fields | 0 % (0/3) | After the Stammdaten are typed in once |
| Relevant notices in the inbox | 100 % (4/4) |  |
| Irrelevant notices kept out | 100 % (4/4) |  |
| Company documents sorted into the right category | 100 % (15/15) |  |
| Company document facts read correctly | 81 % (13/16) | Type, validity, coverage, reference values |
| Facts the app has no field for yet | 2 facts | USt-IdNr., Steuernummer, HRB from documents |

## 1. Inbox

- EVAL-BS-2027-001: alert, fit high
- EVAL-BS-2027-002: alert, fit high
- EVAL-BS-2027-003: alert, fit high
- EVAL-BS-2027-004: alert, fit high

## 2. Document library (15 company documents)

| Document | Category (want) | Facts | What went wrong |
|---|---|---|---|
| 01-Handwerksrolle-Eintragung | certificate | 0/1 | validFrom wrong in {"issuer":"Handwerkskammer Beispielstadt (fiktiv)","type":"Handwerksrolle"}; 1 extra facts |
| 02-Zertifikat-DIN14675-aktuell | certificate | 1/1 |  |
| 03-Zertifikat-DIN14675-alt | certificate | 1/1 |  |
| 04-VdS-Anerkennung-Errichter-BMA | certificate | 1/1 |  |
| 05-Unbedenklichkeitsbescheinigung-Finanzamt | certificate | 0/1 | type wrong in {"issuer":"Finanzamt Beispielstadt (fiktiv)","type":"Bescheinigung in Steuersachen (Unbedenklichkeitsbescheinigung)","valid... |
| 06-Unbedenklichkeitsbescheinigung-Krankenkasse | certificate | 1/1 |  |
| 07-Unbedenklichkeitsbescheinigung-Berufsgenossenschaft | certificate | 1/1 |  |
| 08-Versicherungsbestaetigung-Betriebshaftpflicht | insurance | 1/1 |  |
| 09-Handelsregisterauszug | other | 0/0 | no field for registerCourt, registerNumber |
| 10-Unternehmensprofil-Stammdaten | other | 3/3 | no field for employees, taxNumber, vatId |
| 11-Referenzschreiben-Grundschule-Muehlbach | reference | 1/1 |  |
| 12-Referenzschreiben-Seniorenzentrum | reference | 1/1 |  |
| 13-Referenzschreiben-Sporthalle-RWA | reference | 1/1 |  |
| 14-Referenzschreiben-Verwaltungsgebaeude | reference | 1/1 |  |
| 15-Angebot-BMA-Feuerwehrhaus | past_bid | 0/1 | submittedOn wrong in {"buyer":"Gemeinde Musterbach (fiktiv)","cpv":["45312100","31625200"],"title":"Brandmeldeanlage Feuerwehrhaus Muster... |

## 3. Tenders

### EVAL-BS-2027-001 Neubau Gesamtschule Beispielstadt-Ost – Brandmeldeanlage nach DIN 14675

File `Vergabeunterlagen.pdf` · analysis done in 21 s · cost 0.96 ct

| | Fact | Critical | Expected | Extracted (page: quote) |
|---|---|---|---|---|
| ✅ | deadline_offer | yes | {"at":"2027-01-21T11:00:00+01:00"} | {"at":"2027-01-21T11:00:00+01:00"} (p.1: Angebotsfrist: 21.01.2027, 11:00 Uhr) |
| ✅ | deadline_questions | yes | {"at":"2027-01-11T12:00:00+01:00"} | {"at":"2027-01-11T12:00:00+01:00"} (p.1: Bieterfragen sind bis zum 11.01.2027, 12:00 Uhr über die Vergabeplattform zu stellen.) |
| ✅ | deadline_binding | yes | {"at":"2027-03-22"} | {"at":"2027-03-22T00:00:00+01:00"} (p.1: Bindefrist: 22.03.2027) |
| ✅ | execution_period |  | {"from":"2027-03-07","to":"2027-09-03"} | {"from":"2027-03-07T00:00:00+01:00","to":"2027-09-03T00:00:00+02:00"} (p.1: Ausführung: Beginn 07.03.2027, Fertigstellung 03.09.2027) |
| ✅ | submission_form |  | {"mode":"electronic"} | {"mode":"electronic"} (p.1: Die Angebote sind elektronisch in Textform über die Vergabeplattform einzureichen.) |
| ✅ | reference_requirement | yes | {"count":3,"mandatory":true,"minValueCents":10000000,"years":5} | {"count":3,"mandatory":true,"minValueCents":10000000,"trade":"Brandmeldeanlagen","years":5} (p.2: Der Bieter hat mindestens drei vergleic... |
| ✅ | certificate_requirement | yes | {"mandatory":true,"type":"DIN 14675"} | {"mandatory":true,"type":"DIN 14675"} (p.2: Nachweis der Zertifizierung als Fachfirma nach DIN 14675 (gültig mindestens bis zum Ablauf d... |
| ✅ | certificate_requirement | yes | {"mandatory":true,"type":"Handwerksrolle"} | {"mandatory":true,"type":"Handwerksrolle"} (p.2: Nachweis der Eintragung in die Handwerksrolle.) |
| ✅ | certificate_requirement | yes | {"mandatory":true,"type":"Unbedenklichkeitsbescheinigung Finanzamt"} | {"mandatory":true,"type":"Unbedenklichkeitsbescheinigung des Finanzamtes"} (p.2: Unbedenklichkeitsbescheinigung des Finanzamtes, nicht ä... |
| ✅ | certificate_requirement | yes | {"mandatory":true,"type":"Unbedenklichkeitsbescheinigung Krankenkasse"} | {"mandatory":true,"type":"Unbedenklichkeitsbescheinigung der Krankenkasse"} (p.2: Unbedenklichkeitsbescheinigung der Krankenkasse über d... |
| ✅ | certificate_requirement |  | {"mandatory":false,"type":"PQ-VOB"} | {"mandatory":false,"type":"PQ-VOB"} (p.2: Die Präqualifikation (PQ-VOB) kann die Einzelnachweise ersetzen.) |
| ✅ | insurance_requirement | yes | {"mandatory":true,"minCoverageCents":300000000} | {"kind":"Betriebshaftpflicht","mandatory":true,"minCoverageCents":300000000} (p.2: Nachweis einer Betriebshaftpflichtversicherung mit ein... |
| ✅ | turnover_requirement | yes | {"mandatory":true,"minAnnualCents":50000000,"years":3} | {"mandatory":true,"minAnnualCents":50000000,"years":3} (p.2: Mindestumsatz von 500.000 EUR netto pro Jahr in den letzten drei Geschäftsj... |
| ✅ | required_form | yes | {"form":"eigenerklaerung"} | {"form":"eigenerklaerung","mandatory":true,"name":"Eigenerklärung zur Eignung (Formblatt 124)"} (p.3: Die Eigenerklärung zur Eignung (F... |
| ✅ | required_form | yes | {"form":"referenzliste"} | {"form":"referenzliste","mandatory":true,"name":"Referenzliste"} (p.3: Die Referenzliste ist auf dem beigefügten Formblatt einzureichen.) |
| ✅ | award_criterion |  | {"name":"Preis","weightPercent":70} | {"name":"Preis","weightPercent":70} (p.3: Zuschlagskriterien: Preis 70 %, Technisches Konzept 30 %) |
| ✅ | award_criterion |  | {"name":"Technisches Konzept","weightPercent":30} | {"name":"Technisches Konzept","weightPercent":30} (p.3: Zuschlagskriterien: Preis 70 %, Technisches Konzept 30 %) |
| ✅ | contract_penalty |  | {"maxPercent":"5","perDayPercent":"0.2"} | {"maxPercent":"5","perDayPercent":"0,2"} (p.4: Vertragsstrafe: 0,2 % der Auftragssumme je Werktag Verzug, höchstens 5 %.) |
| ✅ | warranty |  | {"years":5} | {"years":5} (p.4: Mängelansprüche: Die Verjährungsfrist beträgt 5 Jahre ab Abnahme.) |

Extracted but not in the ground truth (check: noise or missing label?):
- contact {"text":"Herr Probst, Zentrale Vergabestelle, vergabe@beispielstadt.example"} (p.1: Ansprechpartner: Herr Probst, Zentrale Vergabestelle, vergabe@beispielstadt.example)

Checklist: overall **gaps** (want gaps) ✅

| | Requirement | Want | Got | Why |
|---|---|---|---|---|
| ✅ | certificate:DIN 14675 | ok | ok | current certificate valid past the deadline; the expired one must be ignored |
| ✅ | certificate:Handwerksrolle | ok | ok |  |
| ❌ | certificate:Unbedenklichkeitsbescheinigung Finanzamt | expiring | missing | valid +30 days, deadline +35 |
| ✅ | certificate:Unbedenklichkeitsbescheinigung Krankenkasse | ok | ok |  |
| ✅ | certificate:PQ-VOB | missing | missing | optional, firm has no PQ |
| ✅ | insurance | ok | ok | 5 Mio. >= 3 Mio. |
| ❌ | turnover | ok | missing |  |
| ✅ | reference | missing | missing | only 2 of 4 references are >= 100.000 EUR and within 5 years |
| ✅ | form:eigenerklaerung | ok | ok |  |
| ✅ | form:referenzliste | ok | ok |  |

Forms: eigenerklaerung (missing: vault.company.turnover); referenzliste (missing: vault.references.approved) · Eigenerklärung DOCX has company name and USt-IdNr.: ✅

### EVAL-BS-2027-002 Sprinkleranlage Lagerhalle Bauhof Musterbach

File `Vergabeunterlagen.docx` · analysis done in 14 s · cost 0.61 ct

| | Fact | Critical | Expected | Extracted (page: quote) |
|---|---|---|---|---|
| ✅ | deadline_offer | yes | {"at":"2027-01-14T10:00:00+01:00"} | {"at":"2027-01-14T10:00:00+01:00"} (p.1: Angebotsfrist: 14.01.2027, 10:00 Uhr) |
| ❌ | deadline_questions | yes | {"at":"2027-01-04"} | not found |
| ❌ | deadline_binding | yes | {"at":"2027-03-15"} | not found |
| ❌ | execution_period |  | {"from":"2027-02-15","to":"2027-05-16"} | not found |
| ✅ | submission_form |  | {"mode":"electronic"} | {"mode":"electronic"} (p.1: Angebote sind elektronisch über die Vergabeplattform abzugeben.) |
| ✅ | certificate_requirement | yes | {"mandatory":true,"type":"VdS"} | {"mandatory":true,"type":"VdS-Anerkennung als Errichterfirma für Sprinkleranlagen oder gleichwertig"} (p.1: Nachweis der Anerkennung als... |
| ✅ | reference_requirement | yes | {"count":2,"mandatory":true,"years":3} | {"count":2,"mandatory":true,"trade":"Errichtung von Sprinkleranlagen","years":3} (p.1: Der Bieter muss mindestens zwei Referenzen über d... |
| ✅ | certificate_requirement | yes | {"mandatory":true,"type":"Handwerksrolle"} | {"mandatory":true,"type":"Eintragung in die Handwerksrolle oder das Verzeichnis zulassungsfreier Handwerke"} (p.1: Nachweis der Eintragun... |
| ✅ | insurance_requirement | yes | {"mandatory":true,"minCoverageCents":500000000} | {"kind":"Betriebshaftpflicht","mandatory":true,"minCoverageCents":500000000} (p.1: Betriebshaftpflichtversicherung mit einer Deckungssumm... |
| ✅ | turnover_requirement | yes | {"mandatory":true,"minAnnualCents":100000000,"years":3} | {"mandatory":true,"minAnnualCents":100000000,"years":3} (p.1: Mindestumsatz von 1.000.000 EUR pro Jahr in den letzten drei Geschäftsjahr... |
| ✅ | required_form | yes | {"form":"eigenerklaerung"} | {"form":"eigenerklaerung","mandatory":true,"name":"Eigenerklärung zur Eignung (Formblatt 124)"} (p.1: Die Eigenerklärung zur Eignung (F... |
| ✅ | award_criterion |  | {"name":"Preis","weightPercent":100} | {"name":"Preis","weightPercent":100} (p.1: Zuschlagskriterien: Preis 100 %) |
| ✅ | warranty |  | {"years":4} | {"years":4} (p.1: Mängelansprüche: 4 Jahre nach VOB/B.) |

Checklist: overall **gaps** (want gaps) ✅

| | Requirement | Want | Got | Why |
|---|---|---|---|---|
| ✅ | certificate:VdS | missing | missing | the firm's VdS recognition covers fire alarm systems only, not sprinklers |
| ✅ | reference | missing | missing | no sprinkler references at all |
| ✅ | certificate:Handwerksrolle | ok | ok |  |
| ✅ | insurance | ok | ok |  |
| ❌ | turnover | ok | missing | 1,08 / 1,21 / 1,37 Mio. >= 1 Mio. |
| ✅ | form:eigenerklaerung | ok | ok |  |

Forms: eigenerklaerung (missing: vault.company.turnover); referenzliste (missing: vault.references.approved) · Eigenerklärung DOCX has company name and USt-IdNr.: ✅

### EVAL-BS-2027-003 Rahmenvertrag Wartung und Instandsetzung RWA-Anlagen 2027–2029

File `Vergabeunterlagen.pdf` · analysis done in 12 s · cost 0.55 ct

| | Fact | Critical | Expected | Extracted (page: quote) |
|---|---|---|---|---|
| ✅ | deadline_offer | yes | {"at":"2027-01-07T10:00:00+01:00"} | {"at":"2027-01-07T10:00:00+01:00"} (p.1: Schlusstermin für den Eingang der Angebote: 07.01.2027, 10:00 Uhr) · worded 'Schlusstermin fü... |
| ❌ | deadline_questions | yes | {"at":"2026-12-29"} | not found · worded 'Fragen zum Verfahren ... bis spätestens' |
| ❌ | deadline_binding | yes | {"at":"2027-03-08"} | not found |
| ❌ | execution_period |  | {"from":"2027-01-31","to":"2029-01-30"} | not found |
| ✅ | submission_form |  | {"mode":"electronic"} | {"mode":"electronic"} (p.1: Das Angebot ist ausschließlich elektronisch über die Vergabeplattform einzureichen; Papierangebote werden  ... |
| ✅ | certificate_requirement | yes | {"mandatory":true,"type":"Unbedenklichkeitsbescheinigung Finanzamt"} | {"mandatory":true,"type":"Unbedenklichkeitsbescheinigung des Finanzamtes"} (p.2: Mit dem Angebot einzureichen: a) Unbedenklichkeitsbesche... |
| ✅ | certificate_requirement | yes | {"mandatory":true,"type":"Handwerksrolle"} | {"mandatory":true,"type":"Handwerksrolle"} (p.2: b) Nachweis der Eintragung in die Handwerksrolle) |
| ✅ | insurance_requirement | yes | {"mandatory":true,"minCoverageCents":200000000} | {"kind":"Betriebshaftpflicht","mandatory":true,"minCoverageCents":200000000} (p.2: c) Nachweis Betriebshaftpflichtversicherung, Deckung m... |
| ✅ | reference_requirement | yes | {"count":1,"mandatory":true,"years":3} | {"count":1,"mandatory":true,"trade":"Rauchabzugsanlagen (RWA)","years":3} (p.2: d) mindestens eine Referenz über Rauchabzugsanlagen (RWA... |
| ✅ | required_form | yes | {"form":"eigenerklaerung"} | {"form":"eigenerklaerung","mandatory":true,"name":"Eigenerklärung zur Eignung, Formblatt 124"} (p.2: e) Eigenerklärung zur Eignung, For... |
| ✅ | award_criterion |  | {"name":"Preis","weightPercent":60} | {"name":"Preis","weightPercent":60} (p.2: Der Zuschlag erfolgt auf das wirtschaftlichste Angebot. Gewichtung: Preis 60 %, Wartungskonzept... |
| ✅ | award_criterion |  | {"name":"Wartungskonzept","weightPercent":40} | {"name":"Wartungskonzept","weightPercent":40} (p.2: Der Zuschlag erfolgt auf das wirtschaftlichste Angebot. Gewichtung: Preis 60 %, Wartu... |
| ✅ | warranty |  | {"years":2} | {"years":2} (p.2: Für Mängelansprüche gelten 2 Jahre.) |

Checklist: overall **gaps** (want ready) ❌

| | Requirement | Want | Got | Why |
|---|---|---|---|---|
| ❌ | certificate:Unbedenklichkeitsbescheinigung Finanzamt | ok | missing | valid +30 days, deadline +21 |
| ✅ | certificate:Handwerksrolle | ok | ok |  |
| ✅ | insurance | ok | ok |  |
| ❌ | reference | ok | missing | RWA Sporthalle, about 2.5 years ago |
| ✅ | form:eigenerklaerung | ok | ok |  |

Forms: eigenerklaerung (missing: vault.company.turnover); referenzliste (missing: vault.references.approved) · Eigenerklärung DOCX has company name and USt-IdNr.: ✅

---
Ground truth: `fixtures/eval/brandschutz/expected.json`. All companies, people, places and numbers are fictional (MUSTER).
