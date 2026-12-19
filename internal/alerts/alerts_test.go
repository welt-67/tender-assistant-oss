package alerts

import (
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
