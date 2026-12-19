package extract_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/welt-67/tender-assistant/internal/extract"
	"github.com/welt-67/tender-assistant/internal/llm"
)

func fixturePages(t *testing.T) []extract.Page {
	t.Helper()
	b, err := os.ReadFile("../../fixtures/documents/DEMO-2027-BMA-014/Vergabeunterlagen.txt")
	if err != nil {
		t.Fatal(err)
	}
	var pages []extract.Page
	for i, p := range strings.Split(string(b), "\f") {
		pages = append(pages, extract.Page{Number: i + 1, Text: p})
	}
	return pages
}

func mockFacts(t *testing.T, pages []extract.Page) []extract.Fact {
	t.Helper()
	resp, err := llm.Mock{}.Complete(context.Background(), llm.Request{Task: "extract_facts", Input: extract.BuildInput("v.pdf", pages)})
	if err != nil {
		t.Fatal(err)
	}
	facts, err := extract.Validate(resp.Output, pages)
	if err != nil {
		t.Fatal(err)
	}
	return facts
}

func find(facts []extract.Fact, kind string, pred func(extract.Fact) bool) *extract.Fact {
	for i := range facts {
		if facts[i].Kind == kind && (pred == nil || pred(facts[i])) {
			return &facts[i]
		}
	}
	return nil
}

func TestMockExtractsFixtureFacts(t *testing.T) {
	facts := mockFacts(t, fixturePages(t))
	cases := []struct {
		kind  string
		page  int
		check func(extract.Fact) bool
	}{
		{"deadline_offer", 1, func(f extract.Fact) bool { return f.Value["at"] == "2027-01-22T10:00:00+01:00" }},
		{"deadline_questions", 1, func(f extract.Fact) bool { return strings.HasPrefix(f.Value["at"].(string), "2027-01-12") }},
		{"deadline_binding", 1, nil},
		{"execution_period", 1, func(f extract.Fact) bool { return strings.HasPrefix(f.Value["from"].(string), "2027-05-03") }},
		{"submission_form", 1, func(f extract.Fact) bool { return f.Value["mode"] == "electronic" }},
		{"reference_requirement", 2, func(f extract.Fact) bool {
			return f.Value["count"] == float64(3) && f.Value["years"] == float64(3) && f.Value["minValueCents"] == float64(5000000)
		}},
		{"certificate_requirement", 2, func(f extract.Fact) bool { return f.Value["type"] == "DIN 14675" && f.Value["mandatory"] == true }},
		{"certificate_requirement", 2, func(f extract.Fact) bool { return f.Value["type"] == "Handwerksrolle" }},
		{"certificate_requirement", 2, func(f extract.Fact) bool { return f.Value["type"] == "PQ-VOB" && f.Value["mandatory"] == false }},
		{"insurance_requirement", 2, func(f extract.Fact) bool { return f.Value["minCoverageCents"] == float64(300000000) }},
		{"turnover_requirement", 2, func(f extract.Fact) bool { return f.Value["minAnnualCents"] == float64(50000000) }},
		{"award_criterion", 3, func(f extract.Fact) bool {
			return f.Value["name"] == "Preis" && f.Value["weightPercent"] == float64(70)
		}},
		{"contract_penalty", 3, nil},
		{"warranty", 3, func(f extract.Fact) bool { return f.Value["years"] == float64(4) }},
		{"required_form", 4, func(f extract.Fact) bool { return f.Value["form"] == "eigenerklaerung" }},
		{"required_form", 4, func(f extract.Fact) bool { return f.Value["form"] == "referenzliste" }},
	}
	for _, c := range cases {
		f := find(facts, c.kind, c.check)
		if f == nil {
			t.Errorf("missing %s matching check", c.kind)
			continue
		}
		if f.Page != c.page {
			t.Errorf("%s: page %d, want %d", c.kind, f.Page, c.page)
		}
		if f.NeedsReview {
			t.Errorf("%s: quote %q should be verified on its page", c.kind, f.Quote)
		}
	}
}

func TestValidateFlagsQuoteNotOnPage(t *testing.T) {
	pages := []extract.Page{{Number: 1, Text: "Ende der Angebotsfrist: 22.01.2027"}}
	out := `{"facts":[
		{"kind":"deadline_offer","value":{"at":"2027-01-22T10:00:00+01:00"},"page":1,"quote":"Ende der  Angebotsfrist: 22.01.2027","confidence":0.9},
		{"kind":"deadline_binding","value":{"at":"2027-03-31T23:59:00+02:00"},"page":1,"quote":"Bindefrist: 31.03.2027","confidence":0.9},
		{"kind":"made_up","value":{},"page":1,"quote":"x","confidence":0.9}]}`
	facts, err := extract.Validate(out, pages)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 2 {
		t.Fatalf("got %d facts, want 2 (unknown kind dropped)", len(facts))
	}
	if facts[0].NeedsReview {
		t.Error("whitespace differences must not flag a real quote")
	}
	if !facts[1].NeedsReview || facts[1].Confidence >= 0.5 {
		t.Errorf("quote not on page must be flagged, got %+v", facts[1])
	}
}

func TestValidateRejectsNonJSON(t *testing.T) {
	if _, err := extract.Validate("not json", nil); err == nil {
		t.Fatal("want error")
	}
}
