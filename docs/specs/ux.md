---
name: UI/UX spec
description: How the app should feel and behave; read before building or changing any screen
---
# UI/UX: an assistant at work, not a form

Status: v2, 2026-12-17 (replaces v1). Owner direction: the app must feel like working *with* an AI colleague
(think Claude), not like a 2006 web app where you upload forms and click through tabs. Implemented parts are marked
**[built]**, parts that need backend work are marked **[needs backend]** with a pointer to the item that unblocks them.

Users: owner or office manager of a 3–50 person Bau/Brandschutz firm; little time, wary of AI, not technical. They
are the **expert**. The agents do the reading; the expert decides. Every screen answers one question: *what does
the assistant need from me right now?*

## 1. Principles

1. **Agents are visible.** Several agents work on every tender (reader, analyst, checker, archivist). Their work is
   shown as a live trail of signals, like a model's tool calls: what was done, by whom, what came out, how sure it
   is. Never a bare spinner. **[built, client-derived]** → real signals: `signals.md`.
2. **The expert's attention is the scarce resource.** The app keeps one queue per tender: *places that need you*
   (ambiguity, low confidence, missing proof, unconfirmed deadline). Everything else is quiet. A single
   `‹ 2 / 5 ›` control jumps to the next place. **[built]**
3. **Show it in the document.** Results are marked where they were found: highlight on the page, colour by state.
   A fact is never shown without its source; a source is never more than one click away. **[built]**
4. **High level first.** The tender header holds five things: title, buyer, time left, readiness, open questions.
   Detail is one step down. No CPV codes, no trade tags, no fit reasons on the tender page: alerts already match
   the profile, so "Brandschutz" or "Sprinkler" is noise. **[built]**
5. **Iterative, never final.** Every new upload, answer or confirmation re-runs the agents that depend on it. The
   UI shows that a result is *newer* than what the user saw last ("2 neue Ergebnisse seit Ihrem letzten Besuch").
   **[partly built: re-run on upload; "since last visit" needs signals]**
6. **Motion explains work.** Motion is used for exactly three things: a file being read (page scan), a result
   arriving (it settles into place), and the jump between places that need input. Respect reduced motion. **[built]**
7. **Prepare-only, plain German.** Tool prepares, user decides and submits (ADR 0005). No legal verdicts: "Nachweis
   fehlt noch", never "Sie werden ausgeschlossen". i18n catalog only (ADR 0007).

## 2. Visual language **[built]**

Grounded in the trade: German safety signs and RAL colours, DIN-style lettering.

| Token | Value | Use |
|---|---|---|
| `ink` | RAL 7016 Anthrazit `#383E42` (text `#2A2F33`) | text, primary buttons |
| `paper` | `#EDEFEC` | app background (drafting film) |
| `sheet` | `#FFFFFF` | documents and panels |
| `agent` | RAL 5017 Verkehrsblau `#005387` | anything an agent did or is doing |
| `attention` | RAL 1003 Signalgelb `#F9A800`, highlight `#FFE58A` | needs the expert: the highlighter pen |
| `ok` | RAL 6032 Signalgrün `#237F52` | confirmed, proof on file |
| `stop` | RAL 3001 Signalrot `#A02128` | missing mandatory proof, failure |

Type: **Barlow** (DIN-like) for text, **Barlow Semi Condensed** for numbers that matter (days left, counts).
Loaded from Google Fonts on web with a system fallback; bundle the files before pilots (7.x, privacy).
Shapes: documents are white sheets with a hard 1px edge; agent output sits on a blue rule at its left; things that
need the expert carry a yellow highlighter mark. No gradients, no drop-shadow cards.

## 3. App frame **[built]**

```
┌──────────────────────────────────────────────────────────────────────────────┐
│ Ausschreibungsassistent   Eingang  Ausschreibungen  Dokumente  Nachweise  …   ● 2 Agenten arbeiten │
├──────────────────────────────────────────────────────────────────────────────┤
│ screen                                                                         │
└─ footer: Das Tool bereitet vor, Sie entscheiden. Keine Rechtsberatung. ────────┘
```
- The agent pulse at top right is always visible. It says how many agents work, or how many jobs wait when none
  works, and opens the agent overview (§5.1). **[built, `GET /agents`]**

## 4. Screens and flows

### 4.1 Eingang (inbox / briefing) **[built]**
Opens with a **briefing** written like an assistant's message, not a table header:
> "6 passende Ausschreibungen. 2 enden in den nächsten 14 Tagen. Bei einer liegen alle genannten Nachweise vor."

Below, one compact row per notice:
```
│ 18 Tage │ Erneuerung der Brandmeldeanlage Gesamtschule Rheinfeld-Süd        │ 420.000 € │
│         │ Stadt Rheinfeld (fiktiv)                                          │           │
│         │ ● 2 Nachweise vorhanden  ● 1 fehlt   ↺ ähnlich: Rathaus Rheinfeld │ Öffnen  ✕ │
```
- Days left is the visual anchor (condensed numeral). Fit is the sort order, not a badge. Reasons and CPV tags are
  gone; they live in the notice detail only.
- The proof line and "similar past bid" come from the archivist's scan (ADR 0011).
- `✕` = "nicht relevant" (feedback signal). Dismissed rows collapse to one muted line.
- **Later [needs backend 2.2/signals]:** "Neu seit gestern" divider; briefing text produced by the digest agent.

### 4.2 Tender page **[built]**
```
┌ Erneuerung der Brandmeldeanlage …                                   ┐
│ Stadt Rheinfeld · 35 Tage bis Abgabe (22.01.2027 10:00) [Quelle]    │
│ [ Bereit ▮▮▮▮▯ 3 Lücken ]   [ Braucht Sie: ‹ 1 / 6 › ]  Status ▾    │
├──────────────────────────────────────────┬──────────────────────────┤
│ Überblick | Prüfen | Unterlagen          │ Arbeitsspur (agents)      │
│                                          │ ● Leser  4 Seiten gelesen │
│  (tab content)                           │ ● Analyst 19 Angaben …    │
│                                          │ ● Prüfer 3 Lücken         │
│                                          │ ● Archivar 1 ähnl. Angebot│
└──────────────────────────────────────────┴──────────────────────────┘
```
- **Header** = the five things in principle 4, nothing else. Status (vorbereiten/abgegeben/…) is a small menu.
- **Überblick:** at most 6 key lines: Abgabe, Bieterfragen bis, Bindefrist, Ausführung, Zuschlag (e.g. "Preis 70 %,
  Wartungskonzept 30 %"), Eignung in one sentence. Each line has its source. Upload zone if no documents yet.
- **Prüfen (review):** the document with marks, plus the focus card for the current place (see 4.3).
- **Unterlagen:** files of the tender (with the parse animation) and the form drafts to download.
- **Arbeitsspur (right rail, below content on phone):** the signal trail (section 5).
- Old "Anforderungen" checklist rows become places in the review queue plus the readiness meter; the full list
  is still reachable as "Alle Anforderungen" inside Prüfen.

### 4.3 Review: "places that need you" **[built]**
The queue for one tender, in this order:
1. Facts with `needsReview` (quote not found, low confidence, schema failure, conflicting values).
2. Checklist items `missing` or `unclear` that are mandatory, then `expiring`.
3. Unconfirmed deadlines (`deadline_offer`, `deadline_questions`, `deadline_binding`) – recall-critical.

Criteria that already have a proof on file are not asked again; they stay visible in "Alle Anforderungen".

Each place shows: what the agent read (value), where (page with the quote highlighted in the page text), why it
needs the expert (one line: "Zitat nicht eindeutig gefunden", "Kein Nachweis in Ihren Dokumenten"), and at most two
actions: **Stimmt** (confirm) / **Korrigieren** (later, 3.3) or **Nachweis hochladen** / **Zu Firma**.

Controls: `‹` `›` buttons, keys `←` `→` (also `j` `k`), `Enter` confirms. After confirming, the place resolves with a
short tick and the cursor moves to the next one. Empty queue = "Nichts offen. Die Agenten melden sich, wenn sich
etwas ändert."

Document marks (page text view): yellow highlighter = needs you; blue underline = found by an agent; green
underline = confirmed by you. The current place scrolls into view and pulses once.

**Later:**
- Correct a value inline, and "nicht relevant für uns" (needs `PATCH /facts/{id}`, 3.3 / 5.3 override) **[needs backend]**.
- Real PDF page rendering with highlight boxes (needs word coordinates from the sidecar) **[needs backend 3.4]**.
- Ask the agent about this place ("Warum?") → Q&A per tender (8.4) **[needs backend]**.

### 4.4 Upload and parsing **[built]**
Uploading must feel immediate:
1. Drop zone on web (drag & drop) plus a button. Files appear as sheets instantly, before the server answers.
2. Each sheet animates through its stages: *hochgeladen → wird gelesen (scan line over a page) → n Seiten → wird
   analysiert → n Angaben gefunden*. Failure stays on that file only, with the reason and "Erneut versuchen".
3. Results then *arrive* in the trail and the review counter goes up – the user sees the agents' output land.

Today the server reports one job per tender (`stage`, `done/total`) and a status per document, so per-file stages
are approximated. **[needs backend 3.6]** per-file progress and per-file retry; signals give exact per-file events.

### 4.5 Dokumente (company library) **[built: drop zone + parse animation + trail-style results]**
Same upload pattern. Each document shows what the archivist found (certificate, insurance, reference, turnover,
past bid) as agent output with a source, and where it is used ("deckt Nachweis in 2 Ausschreibungen" – **[needs
backend]** reverse lookup).

### 4.6 Nachweise (vault), Einstellungen
Unchanged in structure; get the new visual language. Onboarding wizard (5.5) should be built as a conversation-like
sequence of questions with the library upload as step one, not as a long form.

## 5. The agent trail (Arbeitsspur)
Each entry: agent, verb phrase, result, time, confidence when relevant, link to what it touched.

| Agent | Today derived from | Example |
|---|---|---|
| Leser (parser) | `documents[].status/pages`, `job.stage=stage.parse` | "Vergabeunterlagen.pdf gelesen, 4 Seiten" |
| Analyst (extraction) | `facts[]` (model, promptVersion, confidence) | "19 Angaben gefunden, 1 unsicher" |
| Prüfer (checklist) | `GET /checklist` | "Mit Ihren Nachweisen abgeglichen: 3 Lücken" |
| Archivar (library/past bids) | `GET /similar`, alert scan | "1 ähnliches früheres Angebot gefunden" |
| Sie (the expert) | `facts[].confirmed`, status changes | "Angebotsfrist bestätigt" |

**[built, client-derived]**: the trail is computed in the client from current state, so it has no real timestamps
and no history. **[needs backend]**: `signals.md` defines the `signals` table and `GET /tenders/{id}/signals`
(+ SSE stream) that replace the derivation 1:1 – the component takes a `Signal[]` either way.

### 5.1 Agent overview (`/agents`) **[built]**
One page that answers "who works on what, who waits, what did the AI cost". Polls `GET /agents` every 4 s.

- Three tiles: working (with names), waiting (with who is next), AI cost this month (today, rough cost per tender,
  pilot budget bar).
- Queue: running first, then waiting by age. Each row names the agent, the tender or file, the stage and since when,
  and links to the tender or the document library.
- Team: one card per agent with a persona, what it does, a motto, its state, and whether it uses a model. Agents
  that use a model show this month's cost and calls. The others say "Reine Software · kostet nichts".

The cast is the trail's cast (`Signal.actor`), so names match everywhere. Copy lives in `agent.*` and
`agents.persona.*`.

| Key | Persona | Queue work | Model tasks (`usage_events.task`) |
|---|---|---|---|
| scout | Sven, Suchagent | none, runs on a schedule | none |
| reader | Lena, Leserin | tender jobs that wait or parse | none |
| analyst | Theo, Analyst | tender jobs in `stage.extract` | `extract_facts` |
| checker | Petra, Prüferin | none, runs inside the analysis | none |
| archivist | Ali, Archivar | library document jobs, `stage.match` | `extract_company_facts`, `evidence_fit` |
| assistant | Klara, Assistentin | none, answers in the chat | `chat.step`, `chat_summary` |

The mapping lives in one table, `agentRoster` in `internal/httpapi/agents.go`. A new model task with no row there
still counts in the monthly total but in no agent's cost.

## 6. States and copy rules
- Running: say which agent does what ("Analyst liest Seite 3 von 12"), never "Bitte warten".
- Low confidence: yellow mark + reason, never hidden.
- Empty: tell the next action ("Laden Sie die Vergabeunterlagen hoch – die Agenten lesen sie sofort").
- Errors: what failed, on which file, what to do. No apologies.
- Wording: "Nachweis fehlt noch", never legal assessment. Footer disclaimer stays.

## 7. Accessibility and devices
Keyboard: every action reachable; review shortcuts in 4.3; visible focus. Reduced motion: no scan line or pulse,
instant state changes. Phone (375 px): trail moves under the content, header wraps, review card above the page text.

## 8. Hand-off: what other agents build next
| Item | What | Depends on |
|---|---|---|
| UX-1 | `signals` table + API + SSE; swap the client derivation for it (table, writers and `GET /tenders/{id}/signals` built; SSE + client swap open) | `signals.md`, backend |
| UX-2 | Fact correction + "not relevant" in the review card | 3.3, 5.3 |
| UX-3 | Per-file progress and retry in the upload sheets | 3.6 |
| UX-4 | Rendered PDF pages with highlight boxes | sidecar word boxes |
| UX-5 | "Neu seit Ihrem letzten Besuch" on inbox and tender | UX-1 (`seen_at` per user) |
| UX-6 | Briefing text from the digest agent instead of client template | UX-1, 2.2 |
| UX-7 | Onboarding as a guided conversation | 5.5 |
| UX-8 | "Warum?" Q&A on a review place | 8.4 |
| UX-9 | Bundle fonts locally (no Google Fonts request) | before pilots |
