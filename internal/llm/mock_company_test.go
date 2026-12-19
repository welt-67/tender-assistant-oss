package llm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMockCompany(t *testing.T) {
	want := map[string]map[string]any{
		"Versicherungsbestaetigung-Betriebshaftpflicht.txt": {"kind": "insurance", "coverageCents": int64(500000000), "validTo": "2030-12-31"},
		"Unbedenklichkeitsbescheinigung-Finanzamt.txt":      {"kind": "certificate", "type": "Unbedenklichkeitsbescheinigung Finanzamt"},
		"Referenzschreiben-Feuerwache-Nord.txt":             {"kind": "reference", "valueCents": int64(9640000), "finishedOn": "2026-09-15", "trade": "Brandschutz"},
		"Angebot-BMA-Rathaus-Rheinfeld-2025.txt":            {"kind": "past_bid", "buyer": "Stadt Rheinfeld (fiktiv)", "submittedOn": "2025-03-14"},
	}
	for file, w := range want {
		b, err := os.ReadFile(filepath.Join("../../fixtures/library", file))
		if err != nil {
			t.Fatal(err)
		}
		facts := mockCompany("<<<SEITE 1>>>\n" + string(b))
		if len(facts) != 1 {
			t.Fatalf("%s: %d facts: %+v", file, len(facts), facts)
		}
		f := facts[0]
		if f.Kind != w["kind"] || !strings.Contains(string(b), f.Quote) {
			t.Errorf("%s: kind %s, quote %q", file, f.Kind, f.Quote)
		}
		for k, v := range w {
			if k != "kind" && f.Value[k] != v {
				t.Errorf("%s: %s = %v, want %v", file, k, f.Value[k], v)
			}
		}
	}
	if got := mockCompany("<<<SEITE 1>>>\nEinladung zum Sommerfest"); len(got) != 0 {
		t.Errorf("unrelated document: %+v", got)
	}
}
