package fit

import (
	"reflect"
	"testing"

	"github.com/google/uuid"
)

func TestSameProof(t *testing.T) {
	cases := []struct {
		have, want string
		same       bool
	}{
		{"Bescheinigung in Steuersachen", "Unbedenklichkeitsbescheinigung des Finanzamtes", true},
		{"Unbedenklichkeitsbescheinigung Finanzamt", "Unbedenklichkeitsbescheinigung Krankenkasse", false},
		{"Unbedenklichkeitsbescheinigung der Krankenkasse", "Nachweis Sozialversicherungsbeiträge", true},
		{"Unbedenklichkeitsbescheinigung Berufsgenossenschaft", "Bescheinigung der Unfallversicherung", true},
		{"DIN-14675", "Zertifizierung nach DIN 14675", true},
		{"DIN EN 54", "DIN 54", false},
		{"Eintragung Handwerksrolle", "Verzeichnis zulassungsfreier Handwerke", true},
		{"PQ-VOB", "Präqualifikation", true},
		{"VdS-Anerkennung", "VdS", true},
		{"Betriebshaftpflicht", "Haftpflichtversicherung", true},
		{"ISO 9001", "ISO 9001:2015", true},
		{"", "VdS", false},
	}
	for _, c := range cases {
		if got := SameProof(c.have, c.want); got != c.same {
			t.Errorf("SameProof(%q, %q) = %v, want %v", c.have, c.want, got, c.same)
		}
	}
}

func TestScopesIgnoreNegatedParts(t *testing.T) {
	got := Scopes("Die Anerkennung gilt ausschließlich für Brandmeldeanlagen (BMA).\nSie gilt nicht für Sprinkleranlagen, Gaslöschanlagen oder Sprachalarmanlagen.")
	if !reflect.DeepEqual(got, []Scope{ScopeFireAlarm}) {
		t.Errorf("got %v", got)
	}
	got = Scopes("Referenzen über Brandmeldeanlagen, nicht älter als fünf Jahre")
	if !reflect.DeepEqual(got, []Scope{ScopeFireAlarm}) {
		t.Errorf("scope before a negation must count: %v", got)
	}
	got = Scopes("Rauch- und Wärmeabzugsanlage Dreifachsporthalle")
	if !reflect.DeepEqual(got, []Scope{ScopeSmokeVent}) {
		t.Errorf("got %v", got)
	}
}

func TestScopeRule(t *testing.T) {
	req := "Nachweis der Anerkennung als Errichterfirma für Sprinkleranlagen durch VdS"
	cases := []struct {
		evidence string
		want     Verdict
	}{
		{"Anerkennung als Errichterfirma für Brandmeldeanlagen. Gilt nicht für Sprinkleranlagen.", DoesNotFit},
		{"VdS-Anerkennung Errichter Sprinkleranlagen und Brandmeldeanlagen", Fits},
		{"VdS-Anerkennung Nr. 4711", Review},
	}
	for _, c := range cases {
		if got := ScopeRule(req, c.evidence); got.Verdict != c.want || got.By != ByRule {
			t.Errorf("%q: got %+v, want %s", c.evidence, got, c.want)
		}
	}
	if got := ScopeRule("Nachweis der Eintragung in die Handwerksrolle", "irgendwas"); got.Verdict != Fits {
		t.Errorf("a requirement without scope fits any proof of the right kind: %+v", got)
	}
}

func TestJudgeAsksDecisionModelOnlyWhenRulesCannot(t *testing.T) {
	p := Pair{Requirement: uuid.New(), Evidence: uuid.New()}
	req, ev := "Referenzen über Sprinkleranlagen", "Referenzschreiben Lagerhalle Nord"
	if got := Judge(p, req, ev, nil); got.Verdict != Review || got.By != ByRule {
		t.Errorf("without a decision: %+v", got)
	}
	for prob, key := range map[float64]string{0.9: "fit.decision_likely_fits", 0.1: "fit.decision_likely_rejects", 0.5: "fit.decision_unsure"} {
		got := Judge(p, req, ev, Decisions{p: {Probability: prob, Model: "m"}})
		if got.Verdict != Review || got.By != ByDecisionModel || got.Reason.Key != key {
			t.Errorf("uncalibrated p=%.1f must stay a review item with a hint: %+v", prob, got)
		}
	}
	DecisionsCalibrated = true
	defer func() { DecisionsCalibrated = false }()
	for prob, want := range map[float64]Verdict{0.9: Fits, 0.1: DoesNotFit, 0.5: Review} {
		got := Judge(p, req, ev, Decisions{p: {Probability: prob, Model: "m"}})
		if got.Verdict != want || got.By != ByDecisionModel {
			t.Errorf("calibrated p=%.1f: got %+v, want %s", prob, got, want)
		}
	}
	if got := Judge(p, req, ev, Decisions{p: {Probability: 0.99, Refused: true}}); got.Verdict != Review {
		t.Errorf("a refused answer must stay open: %+v", got)
	}
	if got := Judge(p, req, "Sprinkleranlage Lagerhalle Nord", Decisions{p: {Probability: 0.01}}); got.Verdict != Fits || got.By != ByRule {
		t.Errorf("rules win over stored decisions: %+v", got)
	}
}

func TestJudgeThresholdsAndPercent(t *testing.T) {
	p := Pair{Requirement: uuid.New(), Evidence: uuid.New()}
	req, ev := "Referenzen über Sprinkleranlagen", "Referenzschreiben Lagerhalle Nord"
	judge := func(prob float64) Outcome { return Judge(p, req, ev, Decisions{p: {Probability: prob}}) }
	cases := []struct {
		prob    float64
		key     string
		percent int
	}{
		{FitAbove, "fit.decision_likely_fits", 80},
		{0.799, "fit.decision_unsure", 80},
		{RejectBelow, "fit.decision_likely_rejects", 20},
		{0.201, "fit.decision_unsure", 20},
		{0.845, "fit.decision_likely_fits", 85},
		{0.004, "fit.decision_likely_rejects", 0},
	}
	for _, c := range cases {
		got := judge(c.prob)
		if got.Reason.Key != c.key || got.Reason.Params == nil || (*got.Reason.Params)["percent"] != c.percent {
			t.Errorf("uncalibrated p=%v: got %s %+v, want %s with %d%%", c.prob, got.Reason.Key, got.Reason.Params, c.key, c.percent)
		}
	}
	DecisionsCalibrated = true
	defer func() { DecisionsCalibrated = false }()
	for prob, want := range map[float64]Verdict{FitAbove: Fits, 0.799: Review, RejectBelow: DoesNotFit, 0.201: Review} {
		if got := judge(prob); got.Verdict != want {
			t.Errorf("calibrated p=%v: got %s, want %s", prob, got.Verdict, want)
		}
	}
}

func TestScopeRuleMessages(t *testing.T) {
	got := ScopeRule("Referenzen über Sprinkleranlagen und BMA", "Brandmeldeanlage Rathaus")
	if got.Reason.Key != "fit.scope_match" || (*got.Reason.Params)["have"] != Join([]Scope{ScopeFireAlarm}) ||
		(*got.Reason.Params)["want"] != Join([]Scope{ScopeFireAlarm, ScopeSprinkler}) {
		t.Errorf("one shared scope is enough and both sides are named: %+v %+v", got, got.Reason.Params)
	}
	if got := ScopeRule("Nachweis Handwerksrolle", "x"); got.Reason.Key != "fit.matches" || got.Reason.Params != nil {
		t.Errorf("message without parameters must carry none: %+v", got.Reason)
	}
}

func TestScopesSplitSentencesAndSort(t *testing.T) {
	if got := Scopes("Gilt nicht für BMA. Sprinkleranlagen; RWA"); !reflect.DeepEqual(got, []Scope{ScopeSmokeVent, ScopeSprinkler}) {
		t.Errorf("a negation only ends its own sentence: %v", got)
	}
	if got := Scopes("Sprinkleranlagen, Gaslöschanlagen und BMA nach DIN 14675"); !reflect.DeepEqual(got,
		[]Scope{ScopeFireAlarm, ScopeGasExtinguis, ScopeSprinkler}) {
		t.Errorf("scopes come back sorted and without duplicates: %v", got)
	}
}

func TestSameProofByName(t *testing.T) {
	cases := []struct {
		have, want string
		same       bool
	}{
		{"Gewerbeanmeldung (Kopie)", "Gewerbeanmeldung", true},
		{"Gewerbeanmeldung", "Gewerbeanmeldung der Stadt Köln", true},
		{"Gewerbeanmeldung", "DIN 14675", false},
		{"DIN 14675", "Gewerbeanmeldung", false},
		{"Gewerbeanmeldung", "Bauleiterbestellung", false},
		{"VdS", "", false},
	}
	for _, c := range cases {
		if got := SameProof(c.have, c.want); got != c.same {
			t.Errorf("SameProof(%q, %q) = %v, want %v", c.have, c.want, got, c.same)
		}
	}
}

func TestScopedProofs(t *testing.T) {
	for name, want := range map[string]bool{"VdS-Anerkennung": true, "Zertifikat Errichterfirma": true, "DIN 14675": false, "Betriebshaftpflicht": false} {
		if got := Scoped(Canonical(name)); got != want {
			t.Errorf("Scoped(%q) = %v, want %v", name, got, want)
		}
	}
}
