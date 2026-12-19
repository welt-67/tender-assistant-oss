package checklist

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/fit"
	"github.com/welt-67/tender-assistant/internal/library"
)

var day = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func one(t *testing.T, r Requirement, v Vault, deadline *time.Time) api.ChecklistItem {
	t.Helper()
	return Evaluate([]Requirement{r}, v, deadline, day).Items[0]
}

func param(m api.Message, k string) any {
	if m.Params == nil {
		return nil
	}
	return (*m.Params)[k]
}

func TestCountsPerStatus(t *testing.T) {
	v := Vault{Certificates: []api.Certificate{{Id: uuid.New(), Type: "DIN 14675"}}}
	reqs := []Requirement{
		reqWith("certificate", "", map[string]any{"type": "DIN 14675"}),
		reqWith("certificate", "", map[string]any{"type": "DIN 14675"}),
		reqWith("certificate", "", map[string]any{"type": "PQ-VOB"}),
		reqWith("other", "", nil),
	}
	got := Evaluate(reqs, v, nil, day).Counts
	want := map[string]int{"ok": 2, "missing": 1, "expiring": 0, "unclear": 1}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("counts %v, want %v", got, want)
			break
		}
	}
}

func TestCertificateDates(t *testing.T) {
	deadline := day.AddDate(0, 1, 0)
	cert := func(validTo time.Time) Vault {
		return Vault{Certificates: []api.Certificate{{Id: uuid.New(), Type: "DIN 14675", ValidTo: d(validTo)}}}
	}
	r := reqWith("certificate", "", map[string]any{"type": "DIN 14675"})
	cases := []struct {
		name    string
		validTo time.Time
		status  api.ChecklistStatus
		detail  string
	}{
		{"valid until now", day, "expiring", "detail.expires_before_deadline"},
		{"expired a second ago", day.Add(-time.Second), "missing", "detail.expired"},
		{"valid exactly until the deadline", deadline, "ok", "detail.evidence_found"},
		{"ends a second before the deadline", deadline.Add(-time.Second), "expiring", "detail.expires_before_deadline"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			it := one(t, r, cert(c.validTo), &deadline)
			if it.Status != c.status || it.Detail.Key != c.detail {
				t.Fatalf("got %s %s, want %s %s", it.Status, it.Detail.Key, c.status, c.detail)
			}
		})
	}
	it := one(t, r, cert(day.Add(-time.Second)), &deadline)
	if param(it.Detail, "validTo") != "2026-12-17" || it.Fix == nil || *it.Fix != "add_certificate" {
		t.Errorf("expired detail and fix: %+v %v", it.Detail, it.Fix)
	}
	it = one(t, r, cert(deadline.Add(-time.Second)), &deadline)
	if param(it.Detail, "deadline") != "2027-01-17" || param(it.Detail, "validTo") != "2027-01-17" {
		t.Errorf("expiring detail: %+v", it.Detail.Params)
	}
	if it := one(t, r, cert(day.AddDate(0, 0, 1)), nil); it.Status != "ok" {
		t.Errorf("without a deadline only expiry counts: %s", it.Status)
	}
}

func TestCertificatePicksLongestValidAndMarksOthers(t *testing.T) {
	short, long, unlimited := uuid.New(), uuid.New(), uuid.New()
	v := Vault{Certificates: []api.Certificate{
		{Id: short, Type: "DIN 14675", Issuer: "A", ValidTo: d(day.AddDate(0, 6, 0))},
		{Id: long, Type: "DIN 14675", ValidTo: d(day.AddDate(2, 0, 0))},
	}}
	r := reqWith("certificate", "", map[string]any{"type": "DIN 14675"})
	it := one(t, r, v, nil)
	ev := (*it.Evidence)[0]
	if ev.Id != long.String() || ev.Label != "DIN 14675" || ev.Kind != "certificate" {
		t.Fatalf("chosen evidence %+v", ev)
	}
	for _, c := range *it.Candidates {
		switch c.Evidence.Id {
		case short.String():
			if c.Verdict != "does_not_fit" || c.Reason.Key != "fit.newer_chosen" || c.Evidence.Label != "DIN 14675 (A)" {
				t.Errorf("older certificate: %+v", c)
			}
		case long.String():
			if c.Verdict != "fits" {
				t.Errorf("chosen certificate: %+v", c)
			}
		}
	}
	v.Certificates = append(v.Certificates, api.Certificate{Id: unlimited, Type: "DIN 14675"})
	if it := one(t, r, v, nil); (*it.Evidence)[0].Id != unlimited.String() {
		t.Errorf("a certificate without end date wins: %+v", it.Evidence)
	}
	v.Certificates = []api.Certificate{{Id: unlimited, Type: "DIN 14675"}, {Id: long, Type: "DIN 14675", ValidTo: d(day.AddDate(9, 0, 0))}}
	if it := one(t, r, v, nil); (*it.Evidence)[0].Id != unlimited.String() {
		t.Errorf("a dated certificate never replaces one without end date: %+v", it.Evidence)
	}
}

func TestInsuranceCoverage(t *testing.T) {
	id := uuid.New()
	v := Vault{Library: library.Evidence{Certificates: []api.Certificate{{Id: id, Type: "Betriebshaftpflicht"}},
		CoverageCents: map[uuid.UUID]int64{id: 300000000}}}
	at := reqWith("insurance", "", map[string]any{"minCoverageCents": float64(300000000)})
	it := one(t, at, v, nil)
	if it.Status != "ok" || it.Detail.Key != "detail.coverage_ok" || param(it.Detail, "coverageCents") != int64(300000000) {
		t.Errorf("coverage exactly at minimum: %s %+v", it.Status, it.Detail)
	}
	if param(it.Label, "kind") != "Betriebshaftpflicht" || param(it.Label, "minCoverageCents") != int64(300000000) || it.Label.Key != "req.insurance" {
		t.Errorf("default insurance kind and label: %+v", it.Label)
	}
	v.Library.CoverageCents = nil
	if it := one(t, at, v, nil); it.Status != "ok" || it.Detail.Key != "detail.check_coverage" {
		t.Errorf("unknown coverage is ok with a hint: %s %s", it.Status, it.Detail.Key)
	}
	noMin := reqWith("insurance", "", map[string]any{"kind": "Haftpflichtversicherung"})
	if it := one(t, noMin, v, nil); it.Status != "ok" || it.Detail.Key != "detail.evidence_found" || param(it.Label, "minCoverageCents") != nil {
		t.Errorf("insurance without minimum: %s %+v", it.Status, it.Label)
	}
}

func TestUnsureReadingNeedsReview(t *testing.T) {
	id := uuid.New()
	v := Vault{Library: library.Evidence{Certificates: []api.Certificate{{Id: id, Type: "DIN 14675"}}, Unsure: map[uuid.UUID]bool{id: true}}}
	it := one(t, reqWith("certificate", "", map[string]any{"type": "DIN 14675"}), v, nil)
	if it.Status != "unclear" || it.Detail.Key != "detail.fit_review" || (*it.Candidates)[0].Reason.Key != "fit.unsure_reading" {
		t.Fatalf("a certificate read with low confidence goes to review: %s %+v", it.Status, it.Candidates)
	}
}

func TestReferenceLimits(t *testing.T) {
	ref := func(value *int64, finished *time.Time) api.Reference {
		r := api.Reference{Id: uuid.New(), ProjectName: "BMA Schule", Client: "Stadt", Trade: "Brandmeldeanlage", ValueCents: value}
		if finished != nil {
			r.FinishedOn = d(*finished)
		}
		return r
	}
	threeYearsAgo := day.AddDate(-3, 0, 0)
	justTooOld := threeYearsAgo.Add(-time.Second)
	r := reqWith("reference", "Referenzen über Brandmeldeanlagen", map[string]any{"years": float64(3), "minValueCents": float64(5e6)})
	cases := []struct {
		name   string
		ref    api.Reference
		status api.ChecklistStatus
		reason string
	}{
		{"finished exactly three years ago", ref(i64(5e6), &threeYearsAgo), "ok", "fit.scope_match"},
		{"finished a second too early", ref(i64(9e6), &justTooOld), "missing", "fit.too_old"},
		{"value one cent short", ref(i64(5e6-1), &threeYearsAgo), "missing", "fit.too_small"},
		{"value unknown", ref(nil, &threeYearsAgo), "unclear", "fit.value_unknown"},
		{"date unknown", ref(i64(5e6), nil), "unclear", "fit.date_unknown"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			it := one(t, r, Vault{References: []api.Reference{c.ref}}, nil)
			cand := (*it.Candidates)[0]
			if it.Status != c.status || cand.Reason.Key != c.reason {
				t.Fatalf("got %s / %s, want %s / %s", it.Status, cand.Reason.Key, c.status, c.reason)
			}
		})
	}
	it := one(t, r, Vault{References: []api.Reference{ref(i64(4e6), &threeYearsAgo)}}, nil)
	if c := (*it.Candidates)[0]; param(c.Reason, "valueCents") != int64(4e6) || param(c.Reason, "minValueCents") != int64(5e6) || c.DecidedBy != "rule" {
		t.Errorf("too small reason: %+v", c)
	}
	if param(it.Label, "years") != 3 || param(it.Label, "minValueCents") != int64(5e6) || it.Label.Key != "req.reference_scope" ||
		param(it.Label, "scope") != fit.Join([]fit.Scope{fit.ScopeFireAlarm}) || param(it.Label, "count") != 1 {
		t.Errorf("label %+v", it.Label.Params)
	}
	if it.Fix == nil || *it.Fix != "add_reference" || param(it.Detail, "have") != 0 || param(it.Detail, "need") != 1 {
		t.Errorf("short detail: %+v %v", it.Detail, it.Fix)
	}
}

func TestReferenceCounts(t *testing.T) {
	sure := api.Reference{Id: uuid.New(), ProjectName: "BMA Schule", Client: "A", Trade: "Brandmeldeanlage"}
	open := api.Reference{Id: uuid.New(), ProjectName: "Lagerhalle", Client: "B"}
	open2 := api.Reference{Id: uuid.New(), ProjectName: "Werkhof", Client: "C"}
	need := func(n float64) Requirement {
		return reqWith("reference", "Referenzen über Brandmeldeanlagen", map[string]any{"count": n, "trade": "Brandschutz"})
	}
	v := Vault{References: []api.Reference{sure, open}}
	if it := one(t, need(1), v, nil); it.Status != "ok" || len(*it.Evidence) != 1 || param(it.Detail, "have") != 1 {
		t.Errorf("one sure for one needed: %s %+v", it.Status, it.Detail)
	}
	it := one(t, need(2), v, nil)
	if it.Status != "unclear" || len(*it.Evidence) != 2 || param(it.Detail, "review") != 1 || param(it.Label, "trade") != "Brandschutz" {
		t.Errorf("one sure plus one open for two needed: %s %+v", it.Status, it.Detail)
	}
	it = one(t, need(3), v, nil)
	if it.Status != "missing" || it.Evidence == nil || len(*it.Evidence) != 2 {
		t.Errorf("short, but open candidates are still shown: %s %+v", it.Status, it.Evidence)
	}
	if it := one(t, need(0), Vault{}, nil); param(it.Label, "count") != 1 || it.Status != "missing" || it.Evidence != nil {
		t.Errorf("count 0 means at least one: %+v", it)
	}
	if it := one(t, need(2), Vault{References: []api.Reference{open, open2}}, nil); it.Status != "unclear" || it.Evidence == nil {
		t.Errorf("only open candidates: %s", it.Status)
	}
	if it := one(t, need(1), Vault{References: []api.Reference{{Id: uuid.New(), ProjectName: "Reinigung", Client: "X", Trade: "Rauchabzug"}}}, nil); it.Evidence != nil || it.Candidates == nil {
		t.Errorf("rejected references are candidates, not evidence: %+v", it)
	}
}

func TestTurnoverWindow(t *testing.T) {
	company := func(years ...int64) Vault {
		var ts []api.TurnoverYear
		for i, a := range years {
			ts = append(ts, api.TurnoverYear{Year: 2023 + i, AmountCents: a})
		}
		return Vault{Company: api.Company{Turnover: &ts}}
	}
	r := func(params map[string]any) Requirement { return reqWith("turnover", "", params) }
	cases := []struct {
		name   string
		v      Vault
		params map[string]any
		status api.ChecklistStatus
		detail string
	}{
		{"exactly at minimum", company(5e7, 5e7, 5e7), map[string]any{"minAnnualCents": float64(5e7)}, "ok", "detail.evidence_found"},
		{"old low year outside window", company(1, 5e7, 5e7, 5e7), map[string]any{"minAnnualCents": float64(5e7)}, "ok", "detail.evidence_found"},
		{"last two years only", company(1, 5e7, 5e7), map[string]any{"minAnnualCents": float64(5e7), "years": float64(2)}, "ok", "detail.evidence_found"},
		{"one year short", company(5e7, 5e7), map[string]any{"minAnnualCents": float64(5e7)}, "missing", "detail.turnover_years_missing"},
		{"one year one cent below", company(5e7, 5e7-1, 5e7), map[string]any{"minAnnualCents": float64(5e7)}, "missing", "detail.turnover_below"},
		{"no minimum stated", company(5e7, 5e7, 5e7), nil, "unclear", "detail.check_manually"},
		{"years 0 means three", company(5e7, 5e7), map[string]any{"years": float64(0)}, "missing", "detail.turnover_years_missing"},
		{"nothing known", Vault{}, nil, "missing", "detail.no_turnover"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			it := one(t, r(c.params), c.v, nil)
			if it.Status != c.status || it.Detail.Key != c.detail {
				t.Fatalf("got %s %s, want %s %s", it.Status, it.Detail.Key, c.status, c.detail)
			}
		})
	}
	it := one(t, r(map[string]any{"minAnnualCents": float64(5e7)}), company(1, 2, 5e7), nil)
	if param(it.Detail, "years") != 2 || (*it.Evidence)[0].Label != "2025" || (*it.Evidence)[0].Kind != "company" {
		t.Errorf("two years below: %+v %+v", it.Detail, it.Evidence)
	}
	it = one(t, r(nil), company(1, 2), nil)
	if param(it.Detail, "have") != 2 || param(it.Detail, "need") != 3 || *it.Fix != "edit_company" || param(it.Label, "years") != 3 {
		t.Errorf("years missing detail: %+v", it.Detail)
	}
}

func TestTurnoverPrefersCompanyOverLibrary(t *testing.T) {
	lib := library.Evidence{Turnover: []api.TurnoverYear{{Year: 2025, AmountCents: 9e7}},
		TurnoverSources: map[int]api.Source{2025: {Filename: "Bilanz.pdf", Page: 3}}}
	empty := []api.TurnoverYear{}
	v := Vault{Company: api.Company{Turnover: &empty}, Library: lib}
	ts, src := v.Turnover()
	if len(ts) != 1 || src(2025) == nil || src(2025).Filename != "Bilanz.pdf" || src(2024) != nil {
		t.Fatalf("empty company turnover falls back to the library: %+v", ts)
	}
	it := one(t, reqWith("turnover", "", map[string]any{"years": float64(1), "minAnnualCents": float64(1)}), v, nil)
	if ev := (*it.Evidence)[0]; ev.Kind != "document" || ev.Label != "2025 – Bilanz.pdf" || ev.Source.Page != 3 {
		t.Errorf("library turnover evidence: %+v", ev)
	}
	own := []api.TurnoverYear{{Year: 2025, AmountCents: 1}}
	v.Company.Turnover = &own
	ts, src = v.Turnover()
	if len(ts) != 1 || ts[0].AmountCents != 1 || src(2025) != nil {
		t.Errorf("company turnover wins and has no document source: %+v", ts)
	}
}

func TestEvidenceTexts(t *testing.T) {
	id := uuid.New()
	v := Vault{Library: library.Evidence{Texts: map[uuid.UUID]string{id: ""}}}
	if got := v.text(id, "Fallback"); got != "Fallback" {
		t.Errorf("an empty library text falls back: %q", got)
	}
	v.Library.Texts[id] = "Volltext"
	if got := v.text(id, "Fallback"); got != "Volltext" {
		t.Errorf("library text wins: %q", got)
	}
	r := Requirement{Source: api.Source{Quote: "Referenzen"}, Params: map[string]any{"trade": "BMA", "type": "", "scope": "Neubau"}}
	if got := r.text(); got != "Referenzen. BMA. Neubau" {
		t.Errorf("requirement text: %q", got)
	}
	if m := msg("x", map[string]any{}); m.Params != nil {
		t.Errorf("empty params are left out: %+v", m)
	}
	if !strings.HasPrefix(refText(api.Reference{ProjectName: "P", Trade: "T"}), "P. T") {
		t.Errorf("reference text")
	}
}

func TestNoCandidatesLeavesListsEmpty(t *testing.T) {
	it := one(t, reqWith("certificate", "", map[string]any{"type": "PQ-VOB"}), Vault{}, nil)
	if it.Candidates != nil || it.Detail.Key != "detail.no_evidence" {
		t.Errorf("nothing of the kind on file: %+v", it)
	}
	it = one(t, reqWith("reference", "Referenzen", nil), Vault{}, nil)
	if it.Candidates != nil || it.Label.Key != "req.reference" || param(it.Label, "scope") != nil {
		t.Errorf("reference without scope and without candidates: %+v", it)
	}
}

func TestPrefillFillsOnlyBlankFields(t *testing.T) {
	s := func(v string) *string { return &v }
	src := func(f string) api.Source { return api.Source{Filename: f} }
	n := 23
	lib := api.Company{Name: "Doc GmbH", LegalForm: s("GmbH"), Street: s("Docweg 1"), Zip: s("10115"), City: s("Berlin"),
		RegisterNumber: s("HRB 9"), RegisterCourt: s("AG Berlin"), VatId: s("DE1"), Employees: &n,
		ContactName: s("Doc Person"), ContactPhone: s("030 1"), ContactEmail: s("doc@x.example")}
	sources := map[string]api.Source{}
	for _, k := range []string{"name", "legalForm", "address", "registerNumber", "vatId", "employees", "contact"} {
		sources["vault.company."+k] = src(k + ".pdf")
	}
	v := Vault{Library: library.Evidence{Company: lib, CompanySources: sources}}
	c, fields := v.mergedCompany()
	got := map[string]string{}
	for _, f := range fields {
		got[f.Field] = f.Value
	}
	want := map[string]string{
		"vault.company.name": "Doc GmbH", "vault.company.legalForm": "GmbH", "vault.company.address": "Docweg 1, 10115 Berlin",
		"vault.company.registerNumber": "AG Berlin HRB 9", "vault.company.vatId": "DE1", "vault.company.employees": "23",
		"vault.company.contact": "Doc Person, 030 1, doc@x.example",
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %q, want %q", k, got[k], w)
		}
	}
	if *c.City != "Berlin" || *c.RegisterCourt != "AG Berlin" || *c.ContactPhone != "030 1" || *c.Employees != 23 {
		t.Errorf("merged company: %+v", c)
	}

	v.Company = api.Company{Name: "Typed", LegalForm: s("KG"), Street: s("Typweg"), Zip: s("1"), City: s("Köln"), RegisterNumber: s("HRA 1"),
		VatId: s("DE2"), Employees: new(int), ContactEmail: s("typed@x.example")}
	c, fields = v.mergedCompany()
	if len(fields) != 0 || c.Name != "Typed" || *c.LegalForm != "KG" || *c.Street != "Typweg" || *c.RegisterNumber != "HRA 1" ||
		*c.VatId != "DE2" || *c.Employees != 0 || *c.ContactEmail != "typed@x.example" || c.ContactName != nil {
		t.Errorf("typed values win and nothing is reported as pre-filled: %+v %+v", c, fields)
	}

	v.Company = api.Company{Street: s("Typweg"), Zip: s(" ")}
	c, _ = v.mergedCompany()
	if *c.Street != "Docweg 1" || *c.Zip != "10115" {
		t.Errorf("an incomplete typed address is replaced as a whole: %+v", c)
	}
	v.Company = api.Company{ContactName: s("Typed Person")}
	if c, _ = v.mergedCompany(); *c.ContactName != "Typed Person" || c.ContactEmail != nil {
		t.Errorf("a typed contact name keeps the library contact out: %+v", c)
	}

	v.Company = api.Company{}
	v.Library.Company = api.Company{RegisterNumber: s("HRB 9"), ContactEmail: s("only@x.example"), Street: s(" ")}
	c, fields = v.mergedCompany()
	got = map[string]string{}
	for _, f := range fields {
		got[f.Field] = f.Value
	}
	if got["vault.company.registerNumber"] != "HRB 9" || got["vault.company.contact"] != "only@x.example" || c.Street != nil {
		t.Errorf("register without court, contact with email only, blank library street ignored: %v %+v", got, c)
	}
	v.Library.CompanySources = nil
	if _, fields = v.mergedCompany(); len(fields) != 0 {
		t.Errorf("values without a source are filled but not reported: %+v", fields)
	}
}

func TestReferenzlisteWithoutReferenceRequirement(t *testing.T) {
	yes, no := true, false
	var all []api.Reference
	for i := range 7 {
		finished := day.AddDate(0, -i, 0)
		all = append(all, api.Reference{Id: uuid.New(), ProjectName: string(rune('A' + i)), ApprovedForSharing: &yes, FinishedOn: d(finished)})
	}
	all[1].ApprovedForSharing = &no
	all = append(all, api.Reference{Id: uuid.New(), ProjectName: "undated", ApprovedForSharing: &yes},
		api.Reference{Id: uuid.New(), ProjectName: "unset"})
	v := Vault{References: all}
	refs, evs := v.referencesFor(nil)
	var names []string
	for _, r := range refs {
		names = append(names, r.ProjectName)
	}
	if strings.Join(names, ",") != "A,C,D,E,F" || len(evs) != referenzlisteMax {
		t.Errorf("newest five approved references: %v", names)
	}
	refs, _ = Vault{References: []api.Reference{all[7], all[0]}}.referencesFor(nil)
	if len(refs) != 2 || refs[0].ProjectName != "A" {
		t.Errorf("undated references come last: %+v", refs)
	}
	refs, _ = v.referencesFor([]api.ChecklistItem{{Type: "reference"}})
	if len(refs) != 0 {
		t.Errorf("a reference requirement without fitting evidence gives an empty list, not the newest ones: %+v", refs)
	}
}

func TestOpenPairsOnlyAsksAboutUnknownScope(t *testing.T) {
	unknownScope, unknownValue, lowConfidence := uuid.New(), uuid.New(), uuid.New()
	long := strings.Repeat("Leistungen vertragsgemäß erbracht. ", 100)
	v := Vault{Library: library.Evidence{
		References: []api.Reference{
			{Id: unknownScope, ProjectName: "Lagerhalle", Client: "A", ValueCents: i64(9e6)},
			{Id: unknownValue, ProjectName: "BMA Schule", Client: "B", Trade: "Brandmeldeanlage"},
			{Id: lowConfidence, ProjectName: "Werkhof", Client: "C", Trade: "Brandmeldeanlage", ValueCents: i64(9e6)},
		},
		Texts:  map[uuid.UUID]string{unknownScope: long},
		Unsure: map[uuid.UUID]bool{lowConfidence: true},
	}}
	r := reqWith("reference", "Referenzen über Brandmeldeanlagen", map[string]any{"minValueCents": float64(1e6), "count": float64(3)})
	it := one(t, r, v, nil)
	open := openPairs([]Requirement{r}, v, []api.ChecklistItem{it})
	if len(open) != 1 || open[0].pair.Evidence != unknownScope {
		t.Fatalf("only the reference with unknown scope goes to the decision model: %+v", open)
	}
	if len(open[0].evidenceText) != maxEvidenceChars || !strings.HasPrefix(long, open[0].evidenceText) {
		t.Errorf("evidence text is cut to %d bytes: %d", maxEvidenceChars, len(open[0].evidenceText))
	}
}
