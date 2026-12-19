package checklist

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/fit"
	"github.com/welt-67/tender-assistant/internal/library"
	"github.com/welt-67/tender-assistant/internal/vault"
)

type Requirement struct {
	ID        uuid.UUID
	Type      string
	Params    map[string]any
	Mandatory bool
	Source    api.Source
}

type Vault struct {
	Company      api.Company
	Certificates []api.Certificate
	References   []api.Reference

	Library   library.Evidence
	Decisions fit.Decisions
}

func (v Vault) text(id uuid.UUID, fallback string) string {
	if t, ok := v.Library.Texts[id]; ok && t != "" {
		return t
	}
	return fallback
}

func (r Requirement) text() string {
	t := r.Source.Quote
	for _, k := range []string{"trade", "type", "scope"} {
		if s := str(r.Params[k]); s != "" {
			t += ". " + s
		}
	}
	return t
}

func candidate(e api.Evidence, o fit.Outcome) api.Candidate {
	return api.Candidate{Evidence: e, Verdict: api.CandidateVerdict(o.Verdict), Reason: o.Reason, DecidedBy: api.CandidateDecidedBy(o.By)}
}

func rejected(e api.Evidence, key string, params map[string]any) api.Candidate {
	return api.Candidate{Evidence: e, Verdict: "does_not_fit", Reason: msg(key, params), DecidedBy: "rule"}
}

func (v Vault) Turnover() ([]api.TurnoverYear, func(year int) *api.Source) {
	if v.Company.Turnover != nil && len(*v.Company.Turnover) > 0 {
		return *v.Company.Turnover, func(int) *api.Source { return nil }
	}
	return v.Library.Turnover, func(year int) *api.Source {
		if s, ok := v.Library.TurnoverSources[year]; ok {
			return &s
		}
		return nil
	}
}

func (v Vault) certificates() []api.Certificate {
	return append(append([]api.Certificate{}, v.Certificates...), v.Library.Certificates...)
}

func (v Vault) references() []api.Reference {
	return append(append([]api.Reference{}, v.References...), v.Library.References...)
}

func (v Vault) evidence(kind api.EvidenceKind, id uuid.UUID, label string) api.Evidence {
	e := api.Evidence{Kind: kind, Id: id.String(), Label: label}
	if src := v.Library.Source(id); src != nil {
		e.Kind, e.Source = "document", src
		e.Label = label + " – " + src.Filename
	}
	return e
}

func msg(key string, params map[string]any) api.Message {
	if len(params) == 0 {
		return api.Message{Key: key}
	}
	return api.Message{Key: key, Params: &params}
}

func fix(f api.ChecklistItemFix) *api.ChecklistItemFix { return &f }

func num(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func Matches(have, want string) bool { return fit.SameProof(have, want) }

func dateStr(t time.Time) string { return t.Format("2006-01-02") }

func Evaluate(reqs []Requirement, v Vault, deadline *time.Time, now time.Time) api.Checklist {
	items := make([]api.ChecklistItem, 0, len(reqs))
	counts := map[string]int{"ok": 0, "missing": 0, "expiring": 0, "unclear": 0}
	for _, r := range reqs {
		it := api.ChecklistItem{RequirementId: r.ID, Type: api.ChecklistItemType(r.Type), Mandatory: r.Mandatory, Source: r.Source}
		switch r.Type {
		case "certificate", "insurance":
			evalCertificate(&it, r, v, deadline, now)
		case "reference":
			evalReference(&it, r, v, now)
		case "turnover":
			evalTurnover(&it, r, v)
		case "form":
			evalForm(&it, r)
		default:
			it.Label = msg("req.other", nil)
			it.Status, it.Detail = "unclear", msg("detail.check_manually", nil)
		}
		counts[string(it.Status)]++
		items = append(items, it)
	}
	return api.Checklist{Overall: overall(items), Items: items, Counts: counts}
}

func overall(items []api.ChecklistItem) api.ChecklistOverall {
	if len(items) == 0 {
		return "no_requirements"
	}
	unclear := false
	for _, it := range items {
		if it.Mandatory && (it.Status == "missing" || it.Status == "expiring") {
			return "gaps"
		}
		if it.Status == "unclear" {
			unclear = true
		}
	}
	if unclear {
		return "cannot_assess"
	}
	return "ready"
}

func evalCertificate(it *api.ChecklistItem, r Requirement, v Vault, deadline *time.Time, now time.Time) {
	want := str(r.Params["type"])
	if r.Type == "insurance" {
		want = str(r.Params["kind"])
		if want == "" {
			want = "Betriebshaftpflicht"
		}
		p := map[string]any{"kind": want}
		if c, ok := num(r.Params["minCoverageCents"]); ok {
			p["minCoverageCents"] = int64(c)
		}
		it.Label = msg("req.insurance", p)
	} else {
		it.Label = msg("req.certificate", map[string]any{"type": want})
	}
	var best *api.Certificate
	var cands []api.Candidate
	review := []api.Evidence{}
	scoped := fit.Scoped(fit.Canonical(want))
	certs := v.certificates()
	for i := range certs {
		c := &certs[i]
		if !fit.SameProof(c.Type, want) {
			continue
		}
		ev := v.evidence("certificate", c.Id, certLabel(c))
		o := fit.Outcome{Verdict: fit.Fits, By: fit.ByRule, Reason: msg("fit.matches", nil)}
		if scoped {
			o = fit.Judge(fit.Pair{Requirement: r.ID, Evidence: c.Id}, r.text(), v.text(c.Id, c.Type+" "+c.Issuer), v.Decisions)
		}
		o = v.unsure(c.Id, o)
		cands = append(cands, candidate(ev, o))
		switch o.Verdict {
		case fit.Review:
			review = append(review, ev)
			continue
		case fit.DoesNotFit:
			continue
		}
		if best == nil || later(c, best) {
			best = c
		}
	}
	if len(cands) > 0 {
		it.Candidates = &cands
	}
	if best == nil && len(review) > 0 {
		it.Evidence = &review
		it.Status, it.Detail = "unclear", msg("detail.fit_review", nil)
		return
	}
	if best == nil {
		it.Status, it.Detail, it.Fix = "missing", msg("detail.no_evidence", nil), fix("add_certificate")
		if len(cands) > 0 {
			it.Detail = msg("detail.no_fitting_evidence", nil)
		}
		return
	}
	markChosen(cands, best.Id.String())
	ev := []api.Evidence{v.evidence("certificate", best.Id, certLabel(best))}
	it.Evidence = &ev
	switch {
	case best.ValidTo != nil && best.ValidTo.Time.Before(now):
		it.Status, it.Detail, it.Fix = "missing", msg("detail.expired", map[string]any{"validTo": dateStr(best.ValidTo.Time)}), fix("add_certificate")
	case best.ValidTo != nil && deadline != nil && best.ValidTo.Time.Before(*deadline):
		it.Status = "expiring"
		it.Detail = msg("detail.expires_before_deadline", map[string]any{"validTo": dateStr(best.ValidTo.Time), "deadline": dateStr(*deadline)})
		it.Fix = fix("add_certificate")
	case r.Type == "insurance" && r.Params["minCoverageCents"] != nil:
		c, _ := num(r.Params["minCoverageCents"])
		p := map[string]any{"minCoverageCents": int64(c)}
		have, known := v.Library.CoverageCents[best.Id]
		switch {
		case !known:

			it.Status, it.Detail = "ok", msg("detail.check_coverage", p)
		case float64(have) < c:
			p["coverageCents"] = have
			it.Status, it.Detail, it.Fix = "missing", msg("detail.coverage_below", p), fix("add_certificate")
		default:
			p["coverageCents"] = have
			it.Status, it.Detail = "ok", msg("detail.coverage_ok", p)
		}
	default:
		it.Status, it.Detail = "ok", msg("detail.evidence_found", nil)
	}
}

func (v Vault) unsure(id uuid.UUID, o fit.Outcome) fit.Outcome {
	if o.Verdict == fit.Fits && v.Library.Unsure[id] {
		return fit.Outcome{Verdict: fit.Review, By: fit.ByRule, Reason: msg("fit.unsure_reading", nil)}
	}
	return o
}

func refText(r api.Reference) string {
	t := r.ProjectName + ". " + r.Trade
	if r.Description != nil {
		t += ". " + *r.Description
	}
	return t
}

func certLabel(c *api.Certificate) string {
	if c.Issuer != "" {
		return c.Type + " (" + c.Issuer + ")"
	}
	return c.Type
}

func markChosen(cands []api.Candidate, id string) {
	for i := range cands {
		if cands[i].Verdict == "fits" && cands[i].Evidence.Id != id {
			cands[i].Verdict, cands[i].Reason, cands[i].DecidedBy = "does_not_fit", msg("fit.newer_chosen", nil), "rule"
		}
	}
}

func later(a, b *api.Certificate) bool {
	if a.ValidTo == nil {
		return true
	}
	if b.ValidTo == nil {
		return false
	}
	return a.ValidTo.Time.After(b.ValidTo.Time)
}

func evalReference(it *api.ChecklistItem, r Requirement, v Vault, now time.Time) {
	need := 1
	if n, ok := num(r.Params["count"]); ok && n > 0 {
		need = int(n)
	}
	years, hasYears := num(r.Params["years"])
	minValue, hasMin := num(r.Params["minValueCents"])
	trade := str(r.Params["trade"])
	p := map[string]any{"count": need}
	if scopes := fit.Scopes(r.text()); len(scopes) > 0 {
		p["scope"] = fit.Join(scopes)
	}
	if hasYears {
		p["years"] = int(years)
	}
	if hasMin {
		p["minValueCents"] = int64(minValue)
	}
	if trade != "" {
		p["trade"] = trade
	}
	it.Label = msg("req.reference", p)
	if p["scope"] != nil {
		it.Label = msg("req.reference_scope", p)
	}
	var ev, review []api.Evidence
	var cands []api.Candidate
	for _, ref := range v.references() {
		e := v.evidence("reference", ref.Id, ref.ProjectName+" ("+ref.Client+")")
		if hasYears && ref.FinishedOn != nil && ref.FinishedOn.Time.Before(now.AddDate(-int(years), 0, 0)) {
			cands = append(cands, rejected(e, "fit.too_old", map[string]any{"years": int(years)}))
			continue
		}
		if hasMin && ref.ValueCents != nil && float64(*ref.ValueCents) < minValue {
			cands = append(cands, rejected(e, "fit.too_small", map[string]any{"valueCents": *ref.ValueCents, "minValueCents": int64(minValue)}))
			continue
		}
		o := fit.Judge(fit.Pair{Requirement: r.ID, Evidence: ref.Id}, r.text(), v.text(ref.Id, refText(ref)), v.Decisions)
		if o.Verdict == fit.Fits && hasMin && ref.ValueCents == nil {
			o = fit.Outcome{Verdict: fit.Review, By: fit.ByRule, Reason: msg("fit.value_unknown", nil)}
		}
		if o.Verdict == fit.Fits && hasYears && ref.FinishedOn == nil {
			o = fit.Outcome{Verdict: fit.Review, By: fit.ByRule, Reason: msg("fit.date_unknown", nil)}
		}
		o = v.unsure(ref.Id, o)
		cands = append(cands, candidate(e, o))
		switch o.Verdict {
		case fit.Fits:
			ev = append(ev, e)
		case fit.Review:
			review = append(review, e)
		}
	}
	if len(cands) > 0 {
		it.Candidates = &cands
	}
	if len(ev) > 0 {
		it.Evidence = &ev
	}
	switch {
	case len(ev) >= need:
		it.Status, it.Detail = "ok", msg("detail.references_found", map[string]any{"have": len(ev), "need": need})
	case len(ev)+len(review) >= need:
		all := append(append([]api.Evidence{}, ev...), review...)
		it.Evidence = &all
		it.Status, it.Detail = "unclear", msg("detail.references_review", map[string]any{"have": len(ev), "review": len(review), "need": need})
	default:
		it.Status, it.Detail, it.Fix = "missing", msg("detail.references_short", map[string]any{"have": len(ev), "need": need}), fix("add_reference")
		if len(review) > 0 {
			all := append(append([]api.Evidence{}, ev...), review...)
			it.Evidence = &all
		}
	}
}

func evalTurnover(it *api.ChecklistItem, r Requirement, v Vault) {
	minA, hasMin := num(r.Params["minAnnualCents"])
	years := 3
	if y, ok := num(r.Params["years"]); ok && y > 0 {
		years = int(y)
	}
	p := map[string]any{"years": years}
	if hasMin {
		p["minAnnualCents"] = int64(minA)
	}
	it.Label = msg("req.turnover", p)
	ts, sourceOf := v.Turnover()
	if len(ts) == 0 {
		it.Status, it.Detail, it.Fix = "missing", msg("detail.no_turnover", nil), fix("edit_company")
		return
	}
	latest := 0
	for _, t := range ts {
		if t.Year > latest {
			latest = t.Year
		}
	}
	below, have := 0, 0
	for _, t := range ts {
		if t.Year > latest-years {
			have++
			if hasMin && float64(t.AmountCents) < minA {
				below++
			}
		}
	}
	ev := []api.Evidence{{Kind: "company", Id: "turnover", Label: fmt.Sprintf("%d", latest)}}
	if src := sourceOf(latest); src != nil {
		ev[0].Kind, ev[0].Source, ev[0].Label = "document", src, fmt.Sprintf("%d – %s", latest, src.Filename)
	}
	it.Evidence = &ev
	switch {
	case have < years:
		it.Status, it.Detail, it.Fix = "missing", msg("detail.turnover_years_missing", map[string]any{"have": have, "need": years}), fix("edit_company")
	case below > 0:
		it.Status, it.Detail = "missing", msg("detail.turnover_below", map[string]any{"years": below})
	case !hasMin:
		it.Status, it.Detail = "unclear", msg("detail.check_manually", nil)
	default:
		it.Status, it.Detail = "ok", msg("detail.evidence_found", nil)
	}
}

func evalForm(it *api.ChecklistItem, r Requirement) {
	form := str(r.Params["form"])
	name := str(r.Params["name"])
	it.Label = msg("req.form", map[string]any{"form": form, "name": name})
	switch form {
	case "eigenerklaerung", "referenzliste":
		ev := []api.Evidence{{Kind: "form", Id: form, Label: form}}
		it.Evidence = &ev
		it.Status, it.Detail, it.Fix = "ok", msg("detail.form_prefill", nil), fix("download_form")
	default:
		it.Status, it.Detail = "unclear", msg("detail.check_manually", nil)
	}
}

type inputs struct {
	reqs     []Requirement
	vault    Vault
	deadline *time.Time
	now      time.Time
}

func load(ctx context.Context, tx pgx.Tx, tenderID uuid.UUID) (inputs, error) {
	var in inputs
	rows, err := tx.Query(ctx, `SELECT r.id, r.type, r.params, r.mandatory, f.doc_id, d.filename, f.page, f.quote
		FROM requirements r JOIN tender_facts f ON f.id = r.fact_id JOIN documents d ON d.id = f.doc_id
		WHERE r.tender_id = $1 ORDER BY r.mandatory DESC, r.type, f.page`, tenderID)
	if err != nil {
		return in, err
	}
	for rows.Next() {
		var r Requirement
		if err := rows.Scan(&r.ID, &r.Type, &r.Params, &r.Mandatory, &r.Source.DocumentId, &r.Source.Filename, &r.Source.Page, &r.Source.Quote); err != nil {
			rows.Close()
			return in, err
		}
		in.reqs = append(in.reqs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return in, err
	}
	if in.deadline, err = Deadline(ctx, tx, tenderID); err != nil {
		return in, err
	}
	v := &in.vault
	if v.Company, err = vault.GetCompany(ctx, tx); err != nil {
		return in, err
	}
	if v.Certificates, err = vault.ListCertificates(ctx, tx); err != nil {
		return in, err
	}
	if v.References, err = vault.ListReferences(ctx, tx); err != nil {
		return in, err
	}
	in.now = time.Now()
	if v.Library, err = library.LoadEvidence(ctx, tx, in.now); err != nil {
		return in, err
	}
	if v.Decisions, err = fit.LoadDecisions(ctx, tx, tenderID); err != nil {
		return in, err
	}
	return in, nil
}

func Load(ctx context.Context, tx pgx.Tx, tenderID uuid.UUID) (api.Checklist, error) {
	in, err := load(ctx, tx, tenderID)
	if err != nil {
		return api.Checklist{}, err
	}
	return Evaluate(in.reqs, in.vault, in.deadline, in.now), nil
}

func Deadline(ctx context.Context, tx pgx.Tx, tenderID uuid.UUID) (*time.Time, error) {
	var extracted *string
	var notice *time.Time
	err := tx.QueryRow(ctx, `SELECT (SELECT value->>'at' FROM tender_facts WHERE tender_id = t.id AND kind = 'deadline_offer'
		ORDER BY confidence DESC LIMIT 1), n.deadline_at FROM tenders t JOIN notices n ON n.id = t.notice_id WHERE t.id = $1`,
		tenderID).Scan(&extracted, &notice)
	if err != nil {
		return nil, err
	}
	if extracted != nil {
		if t, err := time.Parse(time.RFC3339, *extracted); err == nil {
			return &t, nil
		}
	}
	return notice, nil
}
