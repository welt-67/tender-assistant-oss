package alerts

import (
	"reflect"
	"testing"
	"time"
)

func TestScore(t *testing.T) {
	now := time.Now()
	future := now.AddDate(0, 1, 0)
	past := now.AddDate(0, 0, -1)
	v := func(n int64) *int64 { return &n }
	p := Profile{CPVPrefixes: []string{"45312"}, NUTSPrefixes: []string{"DEA"}, Keywords: []string{"Brandschutz"}, ValueMin: v(1000000), ValueMax: v(100000000)}
	cases := []struct {
		name    string
		n       Notice
		match   bool
		wantFit string
	}{
		{"cpv and keyword in NRW", Notice{Title: "BMA mit Brandschutz", CPV: []string{"45312100"}, NUTS: "DEA23", DeadlineAt: &future, ValueCents: v(40000000)}, true, "high"},
		{"cpv only", Notice{Title: "BMA", CPV: []string{"45312100"}, NUTS: "DEA23", DeadlineAt: &future}, true, "medium"},
		{"keyword only", Notice{Title: "Brandschutztüren", CPV: []string{"45421000"}, NUTS: "DEA11", DeadlineAt: &future}, true, "low"},
		{"outside region", Notice{Title: "BMA", CPV: []string{"45312100"}, NUTS: "DE212", DeadlineAt: &future}, false, ""},
		{"deadline passed", Notice{Title: "BMA", CPV: []string{"45312100"}, NUTS: "DEA23", DeadlineAt: &past}, false, ""},
		{"too large", Notice{Title: "BMA", CPV: []string{"45312100"}, NUTS: "DEA23", DeadlineAt: &future, ValueCents: v(500000000)}, false, ""},
		{"no trade signal", Notice{Title: "Reinigung", CPV: []string{"90911200"}, NUTS: "DEA41", DeadlineAt: &future}, false, ""},
		{"deadline right now still open", Notice{Title: "BMA", CPV: []string{"45312100"}, NUTS: "DEA23", DeadlineAt: &now}, true, "medium"},
		{"no deadline known", Notice{Title: "BMA", CPV: []string{"45312100"}, NUTS: "DEA23"}, true, "medium"},
		{"value exactly at minimum", Notice{Title: "BMA", CPV: []string{"45312100"}, NUTS: "DEA23", ValueCents: v(1000000)}, true, "medium"},
		{"value exactly at maximum", Notice{Title: "BMA", CPV: []string{"45312100"}, NUTS: "DEA23", ValueCents: v(100000000)}, true, "medium"},
		{"value one cent below minimum", Notice{Title: "BMA", CPV: []string{"45312100"}, NUTS: "DEA23", ValueCents: v(999999)}, false, ""},
		{"value one cent above maximum", Notice{Title: "BMA", CPV: []string{"45312100"}, NUTS: "DEA23", ValueCents: v(100000001)}, false, ""},
		{"keyword case-insensitive in description", Notice{Title: "Los 3", Description: "BRANDSCHUTZklappen", NUTS: "DEA11"}, true, "low"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, ok := Score(p, c.n, now)
			if ok != c.match {
				t.Fatalf("match %v, want %v", ok, c.match)
			}
			if ok && m.Fit != c.wantFit {
				t.Fatalf("fit %s (score %.2f), want %s", m.Fit, m.Score, c.wantFit)
			}
			if ok && len(m.Reasons) == 0 {
				t.Fatal("a match must carry reasons")
			}
		})
	}
}

func TestScoreValues(t *testing.T) {
	now := time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC)
	p := Profile{CPVPrefixes: []string{"45312", "31625"}, Keywords: []string{"Brandschutz", "Brandmelde", "Rauchabzug", "Sprinkler", ""}}
	cases := []struct {
		name    string
		n       Notice
		score   float64
		fit     string
		reasons []string
	}{
		{"one keyword", Notice{Title: "Brandschutztüren"}, 0.35, "low", []string{"reason.keyword"}},
		{"two keywords", Notice{Title: "Brandschutz und Rauchabzug"}, 0.5, "medium", []string{"reason.keyword", "reason.keyword"}},
		{"four keywords cap at 0.35 and three reasons", Notice{Title: "Brandschutz, Brandmeldeanlage, Rauchabzug, Sprinkler"}, 0.55, "medium",
			[]string{"reason.keyword", "reason.keyword", "reason.keyword"}},
		{"cpv only", Notice{Title: "Los 1", CPV: []string{"90911200", "31625200"}}, 0.65, "medium", []string{"reason.cpv"}},
		{"cpv and one keyword", Notice{Title: "Brandmeldeanlage", CPV: []string{"45312100", "31625200"}}, 0.8, "high", []string{"reason.cpv", "reason.keyword"}},
		{"cpv and all keywords is the maximum", Notice{Title: "Brandschutz Brandmelde Rauchabzug Sprinkler", CPV: []string{"45312100"}}, 1, "high",
			[]string{"reason.cpv", "reason.keyword", "reason.keyword", "reason.keyword"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, ok := Score(p, c.n, now)
			if !ok {
				t.Fatal("no match")
			}
			if diff := m.Score - c.score; diff > 1e-9 || diff < -1e-9 || m.Fit != c.fit {
				t.Fatalf("score %.2f fit %s, want %.2f %s", m.Score, m.Fit, c.score, c.fit)
			}
			var keys []string
			for _, r := range m.Reasons {
				keys = append(keys, r.Key)
			}
			if !reflect.DeepEqual(keys, c.reasons) {
				t.Fatalf("reasons %v, want %v", keys, c.reasons)
			}
		})
	}
	m, _ := Score(p, Notice{Title: "x", CPV: []string{"45312100", "45312200"}}, now)
	if len(m.Reasons) != 1 || m.Reasons[0].Params["code"] != "45312100" {
		t.Errorf("only the first matching CPV code is a reason: %+v", m.Reasons)
	}
	region := Profile{NUTSPrefixes: []string{"DEA1", "DEA2"}, Keywords: []string{"BMA"}}
	m, ok := Score(region, Notice{Title: "BMA", NUTS: "DEA23"}, now)
	if !ok || m.Reasons[0].Key != "reason.region" || m.Reasons[0].Params["nuts"] != "DEA23" {
		t.Errorf("second region prefix must match and be the first reason: %+v %v", m, ok)
	}
	if _, ok := Score(region, Notice{Title: "BMA"}, now); ok {
		t.Error("a notice without NUTS code must not pass a region filter")
	}
}

func TestMIMEHeader(t *testing.T) {
	if got := mimeHeader("3 neue passende Ausschreibungen"); got != "3 neue passende Ausschreibungen" {
		t.Errorf("ASCII subject must stay readable: %q", got)
	}
	got := mimeHeader("Ausschreibung für Köln")
	if got != "=?UTF-8?B?QXVzc2NocmVpYnVuZyBmw7xyIEvDtmxu?=" {
		t.Errorf("non-ASCII subject must be RFC 2047 encoded: %q", got)
	}
}
