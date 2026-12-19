package similar

import (
	"testing"

	"github.com/google/uuid"
)

func TestScore(t *testing.T) {
	n := Item{Kind: "tender", ID: uuid.New(), Title: "Erneuerung der Brandmeldeanlage Gesamtschule Rheinfeld-Süd",
		Text: "Erneuerung der Brandmeldeanlage Gesamtschule Rheinfeld-Süd", Buyer: "Stadt Rheinfeld (fiktiv)", CPV: []string{"45312100"}}
	cases := []struct {
		name string
		past Item
		show bool
	}{
		{"same buyer, CPV and terms", Item{Kind: "document", ID: uuid.New(), Title: "Erneuerung der Brandmeldeanlagen im Rathaus",
			Text: "Erneuerung der Brandmeldeanlagen im Rathaus", Buyer: "Stadt Rheinfeld", CPV: []string{"45312100"}}, true},
		{"CPV class only", Item{Kind: "tender", ID: uuid.New(), Title: "Einbruchmeldeanlage", Text: "Einbruchmeldeanlage", CPV: []string{"45312200"}}, false},
		{"same buyer only", Item{Kind: "tender", ID: uuid.New(), Title: "Unterhaltsreinigung", Text: "Unterhaltsreinigung",
			Buyer: "Stadt Rheinfeld (fiktiv)", CPV: []string{"90911200"}}, false},
		{"terms only", Item{Kind: "tender", ID: uuid.New(), Title: "Brandmeldeanlage Gesamtschule Nord", Text: "Brandmeldeanlage Gesamtschule Nord"}, true},
	}
	for _, c := range cases {
		s, reasons := Score(n, c.past)
		if (s >= Threshold) != c.show {
			t.Errorf("%s: score %.2f, reasons %v", c.name, s, reasons)
		}
	}
	got := Rank(n, []Item{cases[0].past, cases[1].past, {Kind: "tender", ID: n.ID, Title: n.Title, Text: n.Text, CPV: n.CPV}})
	if len(got) != 1 || got[0].Id != cases[0].past.ID {
		t.Fatalf("rank must skip the tender itself and weak matches: %+v", got)
	}
	if terms := (*got[0].Reasons[1].Params)["terms"]; terms != "Brandmeldeanlagen, Erneuerung" {
		t.Errorf("terms shown in the past bid's wording: %v", terms)
	}
}
