package checklist

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/fit"
	"github.com/welt-67/tender-assistant/internal/library"
)

func libraryVault(now time.Time) (Vault, map[string]uuid.UUID) {
	ids := map[string]uuid.UUID{"vds": uuid.New(), "tax": uuid.New(), "bma": uuid.New(), "rwa": uuid.New(), "letter": uuid.New()}
	src := func(name string) api.Source {
		return api.Source{DocumentId: uuid.New(), Filename: name, Page: 1, Quote: name}
	}
	lib := library.Evidence{
		Certificates: []api.Certificate{
			{Id: ids["vds"], Type: "VdS-Anerkennung", ValidTo: d(now.AddDate(1, 0, 0))},
			{Id: ids["tax"], Type: "Bescheinigung in Steuersachen", ValidTo: d(now.AddDate(0, 6, 0))},
		},
		References: []api.Reference{
			{Id: ids["bma"], ProjectName: "Schule", Client: "Gemeinde", Trade: "Brandmeldeanlage", ValueCents: i64(2e7), FinishedOn: d(now.AddDate(-1, 0, 0))},
			{Id: ids["rwa"], ProjectName: "Sporthalle", Client: "Stadt", Trade: "RWA", ValueCents: i64(8e6), FinishedOn: d(now.AddDate(-2, 0, 0))},
			{Id: ids["letter"], ProjectName: "Lagerhalle Nord", Client: "Bauhof", ValueCents: i64(3e7), FinishedOn: d(now.AddDate(-1, 0, 0))},
		},
		Sources: map[uuid.UUID]api.Source{},
		Texts: map[uuid.UUID]string{
			ids["vds"]:    "Anerkennung als Errichterfirma für Brandmeldeanlagen. Sie gilt nicht für Sprinkleranlagen.",
			ids["bma"]:    "Referenzschreiben. Gewerk: Brandmeldeanlage nach DIN 14675",
			ids["rwa"]:    "Referenzschreiben. Gewerk: Rauchabzugsanlage (RWA)",
			ids["letter"]: "Referenzschreiben Lagerhalle Nord. Leistungen vertragsgemäß erbracht.",
		},
		Turnover:        []api.TurnoverYear{{Year: 2023, AmountCents: 108e6}, {Year: 2024, AmountCents: 121e6}, {Year: 2025, AmountCents: 137e6}},
		TurnoverSources: map[int]api.Source{2025: src("Stammdaten.pdf")},
	}
	for id := range lib.Texts {
		lib.Sources[id] = src(id.String())
	}
	return Vault{Library: lib}, ids
}

func reqWith(typ, quote string, params map[string]any) Requirement {
	return Requirement{ID: uuid.New(), Type: typ, Mandatory: true, Params: params, Source: api.Source{Quote: quote}}
}

func verdicts(it api.ChecklistItem) map[string]api.CandidateVerdict {
	out := map[string]api.CandidateVerdict{}
	if it.Candidates != nil {
		for _, c := range *it.Candidates {
			out[c.Evidence.Id] = c.Verdict
		}
	}
	return out
}

func TestMatcherRejectsProofWithWrongScope(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	v, ids := libraryVault(now)
	r := reqWith("certificate", "Nachweis der Anerkennung als Errichterfirma für Sprinkleranlagen durch VdS", map[string]any{"type": "VdS-Anerkennung"})
	it := Evaluate([]Requirement{r}, v, nil, now).Items[0]
	if it.Status != "missing" || it.Detail.Key != "detail.no_fitting_evidence" {
		t.Fatalf("got %s %s", it.Status, it.Detail.Key)
	}
	if verdicts(it)[ids["vds"].String()] != "does_not_fit" {
		t.Errorf("VdS for fire alarms must be rejected for sprinklers: %+v", *it.Candidates)
	}
}

func TestMatcherKnowsProofSynonyms(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	v, _ := libraryVault(now)
	r := reqWith("certificate", "Unbedenklichkeitsbescheinigung des Finanzamtes", map[string]any{"type": "Unbedenklichkeitsbescheinigung Finanzamt"})
	if it := Evaluate([]Requirement{r}, v, nil, now).Items[0]; it.Status != "ok" {
		t.Fatalf("Bescheinigung in Steuersachen must count: %s %s", it.Status, it.Detail.Key)
	}
}

func TestMatcherPicksReferencesByScopeAndAsksAboutUnclearOnes(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	v, ids := libraryVault(now)
	r := reqWith("reference", "mindestens zwei Referenzen über Brandmeldeanlagen", map[string]any{"count": float64(2), "years": float64(3)})
	cl := Evaluate([]Requirement{r}, v, nil, now)
	it := cl.Items[0]
	vs := verdicts(it)
	if vs[ids["bma"].String()] != "fits" || vs[ids["rwa"].String()] != "does_not_fit" || vs[ids["letter"].String()] != "needs_review" {
		t.Fatalf("verdicts %v", vs)
	}
	if it.Status != "unclear" {
		t.Fatalf("one sure + one open reference for two needed must go to review, got %s", it.Status)
	}
	open := openPairs([]Requirement{r}, v, cl.Items)
	if len(open) != 1 || open[0].pair.Evidence != ids["letter"] {
		t.Fatalf("only the letter without a trade goes to the decision model: %+v", open)
	}
	v.Decisions = fit.Decisions{open[0].pair: {Probability: 0.95, Model: "m"}}
	it = Evaluate([]Requirement{r}, v, nil, now).Items[0]
	if it.Status != "unclear" || verdicts(it)[ids["letter"].String()] != "needs_review" {
		t.Fatalf("an uncalibrated yes is a hint for the expert, not a verdict: %s", it.Status)
	}
	fit.DecisionsCalibrated = true
	defer func() { fit.DecisionsCalibrated = false }()
	it = Evaluate([]Requirement{r}, v, nil, now).Items[0]
	if it.Status != "ok" {
		t.Fatalf("after a calibrated yes: %s", it.Status)
	}
	if len(openPairs([]Requirement{r}, v, []api.ChecklistItem{it})) != 0 {
		t.Error("decided pairs must not be asked again")
	}
}

func TestPrefillFromDocuments(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	v, ids := libraryVault(now)
	vat, emp := "DE999123455", 23
	v.Library.Company = api.Company{Name: "Muster GmbH", VatId: &vat, Employees: &emp}
	v.Library.CompanySources = map[string]api.Source{"vault.company.name": {Filename: "HR.pdf"}, "vault.company.vatId": {Filename: "S.pdf"}, "vault.company.employees": {Filename: "S.pdf"}}
	typed := "DE111"
	v.Company = api.Company{VatId: &typed}
	c, fields := v.mergedCompany()
	if c.Name != "Muster GmbH" || *c.VatId != "DE111" || c.Turnover == nil || len(*c.Turnover) != 3 {
		t.Fatalf("typed Stammdaten win, documents fill the rest: %+v", c)
	}
	for _, f := range fields {
		if f.Field == "vault.company.vatId" {
			t.Error("a typed field must not be reported as pre-filled")
		}
	}
	tl := Evaluate([]Requirement{reqWith("turnover", "", map[string]any{"minAnnualCents": float64(1e8), "years": float64(3)})}, v, nil, now).Items[0]
	if tl.Status != "ok" || (*tl.Evidence)[0].Source == nil {
		t.Errorf("library turnover must back the checklist with its source: %+v", tl)
	}
	r := reqWith("reference", "Referenzen über Brandmeldeanlagen", map[string]any{"count": float64(1)})
	refs, _ := v.referencesFor(Evaluate([]Requirement{r}, v, nil, now).Items)
	if len(refs) != 1 || refs[0].Id != ids["bma"] {
		t.Errorf("Referenzliste must hold only fitting references: %+v", refs)
	}
}

func TestUnsureReadingIsReviewNotMissing(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	v, ids := libraryVault(now)
	v.Library.Unsure = map[uuid.UUID]bool{ids["tax"]: true}
	r := reqWith("certificate", "Unbedenklichkeitsbescheinigung des Finanzamtes", map[string]any{"type": "Unbedenklichkeitsbescheinigung Finanzamt"})
	it := Evaluate([]Requirement{r}, v, nil, now).Items[0]
	if it.Status != "unclear" || verdicts(it)[ids["tax"].String()] != "needs_review" {
		t.Fatalf("a proof read with low confidence must reach the expert, got %s", it.Status)
	}
}

func TestReferenceWithoutDateIsReviewNotTooOld(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	v, ids := libraryVault(now)
	v.Library.References[0].FinishedOn = nil
	r := reqWith("reference", "drei Referenzen über Brandmeldeanlagen aus den letzten fünf Jahren", map[string]any{"count": float64(3), "years": float64(5)})
	it := Evaluate([]Requirement{r}, v, nil, now).Items[0]
	if verdicts(it)[ids["bma"].String()] != "needs_review" {
		t.Fatalf("a reference letter without a readable date must be reviewed, not dropped: %v", verdicts(it))
	}
	found := false
	for _, e := range *it.Evidence {
		found = found || e.Id == ids["bma"].String()
	}
	if it.Status != "missing" || !found {
		t.Errorf("still short of three, but the open one goes into the Referenzliste for review: %s", it.Status)
	}
}
