package evalflow

import "testing"

func TestMatchValue(t *testing.T) {
	cases := []struct {
		want, got any
		ok        bool
	}{
		{"2027-01-21T11:00:00+01:00", "2027-01-21T11:00:00+01:00", true},
		{"2027-01-21T11:00:00+01:00", "2027-01-21T10:00:00Z", true},
		{"2027-01-21T11:00:00+01:00", "2027-01-21T12:00:00+01:00", false},
		{"2027-03-22", "2027-03-22T23:59:00+01:00", true},
		{"2027-03-22", "2027-03-22", true},
		{"2027-03-22", "2027-03-23T00:30:00+01:00", false},
		{"Unbedenklichkeitsbescheinigung Krankenkasse", "Unbedenklichkeitsbescheinigung Finanzamt", false},
		{"VdS", "VdS-Anerkennung", true},
		{"Unbedenklichkeitsbescheinigung Finanzamt", "Unbedenklichkeitsbescheinigung des Finanzamtes", true},
		{"Unbedenklichkeitsbescheinigung Krankenkasse", "Unbedenklichkeitsbescheinigung des Finanzamtes", false},
		{"Grundschule Am Mühlbach", "Brandmeldeanlage Grundschule am Muehlbach", true},
		{float64(500000000), float64(500000000), true},
		{float64(500000000), float64(50000000), false},
		{"0.2", "0,2", true},
		{"2024", float64(2024), true},
		{true, false, false},
		{"45312100", []any{"45312100", "31625200"}, true},
		{"x", nil, false},
	}
	for _, c := range cases {
		if got := matchValue(c.want, c.got); got != c.ok {
			t.Errorf("matchValue(%v, %v) = %v, want %v", c.want, c.got, got, c.ok)
		}
	}
}

func TestMatchFactsPairsOneToOne(t *testing.T) {
	want := []ExpectedFact{
		{Kind: "certificate_requirement", Match: map[string]any{"type": "Unbedenklichkeitsbescheinigung Finanzamt"}},
		{Kind: "certificate_requirement", Match: map[string]any{"type": "Unbedenklichkeitsbescheinigung Krankenkasse"}},
	}
	got := []genericFact{
		{Kind: "certificate_requirement", Value: map[string]any{"type": "Unbedenklichkeitsbescheinigung Finanzamt"}},
		{Kind: "certificate_requirement", Value: map[string]any{"type": "Unbedenklichkeitsbescheinigung Finanzamt"}},
	}
	checks, extra := matchFacts(want, got)
	if !checks[0].Found || checks[1].Found || len(checks[1].Diff) != 1 || checks[1].Diff[0] != "type" || len(extra) != 1 {
		t.Fatalf("checks %+v extra %+v", checks, extra)
	}
}

func TestKeyMatches(t *testing.T) {
	if !keyMatches("certificate:VdS", "certificate:VdS-Anerkennung") || keyMatches("insurance", "certificate:Betriebshaftpflicht") ||
		!keyMatches("reference", "reference") || keyMatches("certificate:DIN 14675", "certificate") {
		t.Fatal("keyMatches")
	}
}

func TestProofTypesMatchByCatalogue(t *testing.T) {
	if ok, _ := matchAll(map[string]any{"type": "Unbedenklichkeitsbescheinigung Finanzamt"},
		map[string]any{"type": "Bescheinigung in Steuersachen (Unbedenklichkeitsbescheinigung)"}); !ok {
		t.Error("the same proof under its other official name must count")
	}
	if ok, _ := matchAll(map[string]any{"type": "Unbedenklichkeitsbescheinigung Finanzamt"},
		map[string]any{"type": "Unbedenklichkeitsbescheinigung der Krankenkasse"}); ok {
		t.Error("different proofs must not match")
	}
}
