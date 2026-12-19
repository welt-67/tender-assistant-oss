package similar

import (
	"math"
	"reflect"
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

func TestScoreCPV(t *testing.T) {
	cases := []struct {
		name     string
		n, past  []string
		want     float64
		wantCode string
	}{
		{"same eight digits", []string{"45312100"}, []string{"45312100-5"}, 0.4, "45312100"},
		{"same five digits", []string{"45312100"}, []string{"45312200"}, 0.3, "45312100"},
		{"same four digits", []string{"45312100"}, []string{"45319000"}, 0.15, "45312100"},
		{"four digits ending in 00 are too broad", []string{"45001000"}, []string{"45002000"}, 0, ""},
		{"short codes compare on four digits", []string{"4531"}, []string{"4531"}, 0.15, "4531"},
		{"three digits never match", []string{"453"}, []string{"453"}, 0, ""},
		{"best pair wins", []string{"90911200", "45312100"}, []string{"45312200", "45312100"}, 0.4, "45312100"},
		{"shorter past code falls back to five digits", []string{"45312100"}, []string{"45312"}, 0.3, "45312100"},
		{"five-digit codes on both sides", []string{"45312"}, []string{"45312"}, 0.3, "45312"},
		{"shorter past code falls back to four digits", []string{"45312100"}, []string{"4531"}, 0.15, "45312100"},
		{"past code too short", []string{"45312100"}, []string{"453"}, 0, ""},
		{"first code kept on a tie", []string{"45312100", "45312999"}, []string{"45312200"}, 0.3, "45312100"},
		{"different division", []string{"45312100"}, []string{"90911200"}, 0, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, reasons := Score(Item{CPV: c.n}, Item{CPV: c.past})
			if s != c.want {
				t.Fatalf("score %v, want %v", s, c.want)
			}
			if c.wantCode == "" {
				if len(reasons) != 0 {
					t.Fatalf("reasons %+v", reasons)
				}
				return
			}
			if len(reasons) != 1 || reasons[0].Key != "similar.cpv" || (*reasons[0].Params)["code"] != c.wantCode {
				t.Fatalf("reasons %+v", reasons)
			}
		})
	}
}

func TestTerms(t *testing.T) {
	got := terms("Brandmeldeanlage für die Halle, Haus und Sporthallen; Montage inkl. Feuerwehr-Laufkarten")
	want := map[string]bool{"brandmel": true, "halle": true, "sporthal": true, "feuerweh": true, "laufkart": true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("terms %v, want %v (words under five letters and stop words dropped, stems cut at eight letters)", got, want)
	}
}

func TestScoreTermsAndBuyer(t *testing.T) {
	n := Item{Text: "Brandmeldeanlage Sporthalle Rheinfeld", Buyer: "Stadt Rheinfeld (fiktiv)"}
	s, reasons := Score(n, Item{Text: "Brandmeldeanlagen Turnhalle", Buyer: "stadt  RHEINFELD"})
	if want := 0.425; math.Abs(s-want) > 1e-9 {
		t.Fatalf("score %v, want %v: one of two terms shared plus same buyer", s, want)
	}
	if len(reasons) != 2 || reasons[0].Key != "similar.terms" || reasons[1].Key != "similar.buyer" ||
		(*reasons[0].Params)["terms"] != "Brandmeldeanlagen" || (*reasons[1].Params)["buyer"] != "stadt  RHEINFELD" {
		t.Fatalf("reasons %+v", reasons)
	}
	if s, _ := Score(Item{Text: "x", Buyer: ""}, Item{Text: "y", Buyer: ""}); s != 0 {
		t.Fatalf("two empty buyers are not the same buyer: %v", s)
	}
	full, _ := Score(Item{Text: "Sprinkleranlage", Buyer: "Kreis Nord", CPV: []string{"45343230"}},
		Item{Text: "Sprinkleranlage", Buyer: "Kreis Nord", CPV: []string{"45343230"}})
	if full != 1 {
		t.Fatalf("score is capped at 1: %v", full)
	}
	if got := fold("(fiktiv) Stadt  Nord"); got != "(fiktiv) stadt nord" {
		t.Fatalf("a leading bracket is part of the name: %q", got)
	}
}

func TestDisplayShowsAtMostThreeWordsInPastWording(t *testing.T) {
	got := display([]string{"brandmel", "feuerweh", "sporthal", "sprinkle"}, "Neue Brandmeldeanlage, Feuerwehr-Laufkarten, Sporthalle und Sprinkler")
	if got != "Brandmeldeanlage, Feuerwehr-Laufkarten, Sporthalle" {
		t.Fatalf("display %q", got)
	}
	if got := display([]string{"rauchabz"}, "ohne Treffer"); got != "rauchabz" {
		t.Fatalf("stem without a matching word: %q", got)
	}
}

func TestRankOrdersAndCaps(t *testing.T) {
	n := Item{Kind: "tender", ID: uuid.New(), Text: "Brandmeldeanlage Schule", CPV: []string{"45312100"}}
	mk := func(cpv string) Item {
		return Item{Kind: "document", ID: uuid.New(), Text: "anders", CPV: []string{cpv}}
	}
	weak, mid, strong, strong2, sameIDDoc := mk("45319000"), mk("45312200"), mk("45312100"), mk("45312100"), mk("45312100")
	sameIDDoc.ID = n.ID
	got := Rank(n, []Item{weak, mid, strong, strong2, sameIDDoc})
	if len(got) != MaxResults || got[0].Id != strong.ID || got[1].Id != strong2.ID || got[2].Id != sameIDDoc.ID {
		t.Fatalf("rank must sort by score, keep input order on ties, cap at %d and only skip the tender itself: %+v", MaxResults, got)
	}
	if got := Rank(n, []Item{weak}); len(got) != 0 {
		t.Fatalf("score 0.15 is below the threshold: %+v", got)
	}
	atThreshold := Item{Kind: "document", ID: uuid.New(), Text: "anders", Buyer: "Kreis Nord", CPV: []string{"45319000"}}
	if got := Rank(Item{Kind: "tender", ID: n.ID, Text: n.Text, Buyer: "Kreis Nord", CPV: n.CPV}, []Item{atThreshold}); len(got) != 1 {
		t.Fatalf("score exactly at the threshold (0.15 CPV + 0.2 buyer) is shown: %+v", got)
	}
	if got := Rank(n, []Item{mid}); len(got) != 0 {
		t.Fatalf("score 0.3 is below the threshold: %+v", got)
	}
}
