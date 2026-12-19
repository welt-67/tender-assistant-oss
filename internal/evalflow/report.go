package evalflow

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

var scoreLabels = []struct{ key, label, meaning string }{
	{"tender_critical_recall", "Deadlines + mandatory criteria found", "Goal ≥ 95 % (PoC success criterion)"},
	{"tender_all_facts_recall", "All expected tender facts found", "Includes award criteria, penalties, warranty"},
	{"tender_facts_precision", "Extracted tender facts that match the truth", "Low = noise or wrong values"},
	{"sources_verifiable", "Facts whose quote is on the cited page", "Must be 100 %"},
	{"checklist_items", "Checklist items with the right status", "ok / missing / expiring per requirement"},
	{"checklist_overall", "Tenders with the right overall verdict", "ready / gaps"},
	{"ready_for_review", "Tenders where the expert only reviews", "Forms complete and every checklist status right"},
	{"forms_complete", "Tenders whose forms come out complete", "No Stammdaten typed; values and chosen references checked in the DOCX"},
	{"alerts_recall", "Relevant notices in the inbox", ""},
	{"alerts_irrelevant_filtered", "Irrelevant notices kept out", ""},
	{"library_category", "Company documents sorted into the right category", ""},
	{"library_facts_recall", "Company document facts read correctly", "Type, validity, coverage, reference values"},
	{"library_unsupported_facts", "Facts the app has no field for yet", ""},
}

func pct(s Score) string {
	if s.Total == 0 {
		return "–"
	}
	return fmt.Sprintf("%.0f %% (%d/%d)", s.Rate*100, s.Hit, s.Total)
}

func compact(v any) string {
	if v == nil {
		return ""
	}
	b, _ := json.Marshal(v)
	s := string(b)
	if len(s) > 160 {
		s = s[:157] + "..."
	}
	return strings.ReplaceAll(s, "|", "\\|")
}

func cell(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ")
	if len(s) > 140 {
		s = s[:137] + "..."
	}
	return s
}

func mark(ok bool) string {
	if ok {
		return "✅"
	}
	return "❌"
}

func Markdown(r *Results) string {
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	w("# Flow evaluation: Musterfeld Brandschutztechnik GmbH (MUSTER, fiktiv)")
	w("")
	w("Run %s · duration %s · model `%s` · documents as %s · documents generated for %s · cost %.2f ct (%d LLM calls, %d in / %d out tokens)",
		r.StartedAt.Format("2006-01-02 15:04"), r.Duration, r.Provider, r.Format, r.GeneratedFor, r.Usage.UsedCents, r.Usage.Calls,
		r.Usage.TokensIn, r.Usage.TokensOut)
	w("")
	if strings.HasPrefix(r.Provider, "mock") {
		w("> The mock provider is a set of keyword rules, not a model. Its scores test the plumbing (upload, parsing, provenance, checklist, forms), not extraction quality. Run with `LLM_PROVIDER=openai` for a quality score.")
		w("")
	}
	w("## Scores")
	w("")
	w("| Check | Result | Note |")
	w("|---|---|---|")
	for _, l := range scoreLabels {
		s, ok := r.Scores[l.key]
		if !ok {
			continue
		}
		res := pct(s)
		if l.key == "tender_critical_recall" && s.Total > 0 {
			res += " " + mark(s.Rate >= 0.95)
		}
		if l.key == "library_unsupported_facts" {
			res = fmt.Sprintf("%d facts", s.Total)
		}
		w("| %s | %s | %s |", l.label, res, l.meaning)
	}
	w("")
	if len(r.Problems) > 0 {
		w("**Problems during the run**")
		w("")
		for _, p := range r.Problems {
			w("- %s", p)
		}
		w("")
	}

	w("## 1. Inbox")
	w("")
	var ids []string
	for id := range r.Alerts.Found {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		w("- %s: alert, fit %s", id, r.Alerts.Found[id])
	}
	for _, id := range r.Alerts.Missed {
		w("- %s: ❌ relevant but no alert", id)
	}
	for _, id := range r.Alerts.Wrong {
		w("- %s: ❌ irrelevant but alerted", id)
	}
	w("")

	w("## 2. Document library (15 company documents)")
	w("")
	w("| Document | Category (want) | Facts | What went wrong |")
	w("|---|---|---|---|")
	for _, d := range r.Library {
		hit, total := 0, 0
		var notes []string
		for _, f := range d.Facts {
			if f.Expected.Unsupported {
				notes = append(notes, "no field for "+strings.Join(keys(f.Expected.Match), ", "))
				continue
			}
			total++
			if f.Found {
				hit++
				if f.NeedsReview {
					notes = append(notes, "read with low confidence (bitte prüfen)")
				}
			} else if f.Got != nil {
				notes = append(notes, fmt.Sprintf("%s wrong in %s", strings.Join(f.Diff, ", "), compact(f.Got)))
			} else {
				notes = append(notes, "no "+f.Expected.Kind+" fact")
			}
		}
		if len(d.Extra) > 0 {
			kinds := map[string]int{}
			for _, e := range d.Extra {
				kinds[e.Kind]++
			}
			var parts []string
			for _, k := range sortedKeys(kinds) {
				parts = append(parts, fmt.Sprintf("%d %s", kinds[k], k))
			}
			notes = append(notes, "extra facts: "+strings.Join(parts, ", "))
		}
		if len(d.BadSources) > 0 {
			notes = append(notes, fmt.Sprintf("%d quotes not on the cited page", len(d.BadSources)))
		}
		if d.Analysis != "done" {
			notes = append(notes, "analysis "+d.Analysis)
		}
		cat := d.Category
		if d.Category != d.WantCategory {
			cat = fmt.Sprintf("❌ %s (%s)", d.Category, d.WantCategory)
		}
		w("| %s | %s | %d/%d | %s |", d.File, cat, hit, total, cell(strings.Join(notes, "; ")))
	}
	w("")

	w("<details><summary>Everything read from the company documents</summary>")
	w("")
	for _, d := range r.Library {
		for _, f := range d.Facts {
			if f.Got != nil {
				w("- %s: %s %s%s", d.File, f.Expected.Kind, cell(compact(f.Got)), map[bool]string{true: " (low confidence)"}[f.NeedsReview])
			}
		}
		for _, e := range d.Extra {
			w("- %s: %s %s (extra)", d.File, e.Kind, cell(compact(e.Value)))
		}
	}
	w("")
	w("</details>")
	w("")
	w("## 3. Tenders")
	for _, t := range r.Tenders {
		w("")
		w("### %s %s", t.Notice, t.Title)
		w("")
		if !t.Reached {
			w("❌ %s", t.Error)
			continue
		}
		w("File `%s` · analysis %s in %.0f s · cost %.2f ct", t.File, t.Analysis, t.Seconds, t.CostCents)
		if t.Error != "" {
			w("")
			w("Error: %s", t.Error)
		}
		w("")
		w("| | Fact | Critical | Expected | Extracted (page: quote) |")
		w("|---|---|---|---|---|")
		for _, f := range t.Facts {
			crit := ""
			if f.Expected.Critical {
				crit = "yes"
			}
			got := ""
			if f.Got != nil {
				got = compact(f.Got)
				if !f.Found {
					got = "wrong " + strings.Join(f.Diff, ", ") + ": " + got
				}
				got += fmt.Sprintf(" (p.%d: %s)", f.Page, f.Quote)
			} else {
				got = "not found"
			}
			if f.Expected.Note != "" {
				got += " · " + f.Expected.Note
			}
			w("| %s | %s | %s | %s | %s |", mark(f.Found), f.Expected.Kind, crit, cell(compact(f.Expected.Match)), cell(got))
		}
		if len(t.Extra) > 0 {
			w("")
			w("Extracted but not in the ground truth (check: noise or missing label?):")
			for _, e := range t.Extra {
				w("- %s %s (p.%d: %s)", e.Kind, compact(e.Value), e.Page, cell(e.Quote))
			}
		}
		if len(t.BadSources) > 0 {
			w("")
			w("Quotes not found on the cited page:")
			for _, s := range t.BadSources {
				w("- %s", cell(s))
			}
		}
		w("")
		w("Checklist: overall **%s** (want %s) %s", t.Overall, t.WantOverall, mark(t.Overall == t.WantOverall))
		w("")
		w("| | Requirement | Want | Got | Why |")
		w("|---|---|---|---|---|")
		for _, c := range t.Checklist {
			w("| %s | %s | %s | %s | %s |", mark(c.Got == c.Want), c.Key, c.Want, c.Got, cell(c.Why))
		}
		for _, c := range t.ExtraItems {
			w("| ➕ | %s | – | %s | listed by the app, not in the ground truth |", c.Key, c.Got)
		}
		w("")
		for _, c := range t.Checklist {
			if len(c.Candidates) == 0 {
				continue
			}
			w("Matcher for %s:", c.Key)
			for _, line := range c.Candidates {
				w("- %s", cell(line))
			}
		}
		w("")
		var forms []string
		for _, f := range t.Forms {
			s := string(f.Kind)
			if len(f.MissingFields) > 0 {
				s += " (missing: " + strings.Join(f.MissingFields, ", ") + ")"
			}
			forms = append(forms, s)
		}
		w("Forms: %s · %d fields pre-filled from documents · complete: %s", strings.Join(forms, "; "), t.Prefilled, mark(t.FormsComplete))
		for _, p := range t.FormProblems {
			w("- ❌ %s", p)
		}
		w("")
		if len(t.ReviewLeft) == 0 {
			w("Left for the expert: nothing")
		} else {
			w("Left for the expert: %s", strings.Join(t.ReviewLeft, "; "))
		}
	}
	w("")
	w("---")
	w("Ground truth: `fixtures/eval/brandschutz/expected.json`. All companies, people, places and numbers are fictional (MUSTER).")
	return b.String()
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
