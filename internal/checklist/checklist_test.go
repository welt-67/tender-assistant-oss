package checklist

import (
	"testing"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/library"
)

func d(t time.Time) *openapi_types.Date { return &openapi_types.Date{Time: t} }
func i64(v int64) *int64                { return &v }

func TestEvaluate(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	deadline := now.AddDate(0, 1, 0)
	turnover := []api.TurnoverYear{{Year: 2023, AmountCents: 60000000}, {Year: 2024, AmountCents: 70000000}, {Year: 2025, AmountCents: 40000000}}
	v := Vault{
		Company: api.Company{Name: "X", Turnover: &turnover},
		Certificates: []api.Certificate{
			{Id: uuid.New(), Type: "DIN 14675", Issuer: "A", ValidTo: d(now.AddDate(1, 0, 0))},
			{Id: uuid.New(), Type: "Betriebshaftpflicht", Issuer: "B", ValidTo: d(now.AddDate(0, 0, 10))},
			{Id: uuid.New(), Type: "VdS-Anerkennung", Issuer: "C", ValidTo: d(now.AddDate(0, 0, -1))},
		},
		References: []api.Reference{
			{Id: uuid.New(), ProjectName: "P1", Client: "C", Trade: "Brandschutz", ValueCents: i64(6000000), FinishedOn: d(now.AddDate(-1, 0, 0))},
			{Id: uuid.New(), ProjectName: "P2", Client: "C", Trade: "brandschutz", ValueCents: i64(9000000), FinishedOn: d(now.AddDate(-2, 0, 0))},
			{Id: uuid.New(), ProjectName: "old", Client: "C", Trade: "Brandschutz", ValueCents: i64(9000000), FinishedOn: d(now.AddDate(-5, 0, 0))},
			{Id: uuid.New(), ProjectName: "small", Client: "C", Trade: "Brandschutz", ValueCents: i64(100000), FinishedOn: d(now.AddDate(0, -2, 0))},
		},
	}
	req := func(typ string, mandatory bool, params map[string]any) Requirement {
		return Requirement{ID: uuid.New(), Type: typ, Mandatory: mandatory, Params: params}
	}
	cases := []struct {
		name string
		r    Requirement
		want api.ChecklistStatus
	}{
		{"certificate ok", req("certificate", true, map[string]any{"type": "DIN 14675"}), "ok"},
		{"certificate missing", req("certificate", true, map[string]any{"type": "Unbedenklichkeitsbescheinigung"}), "missing"},
		{"certificate expired", req("certificate", true, map[string]any{"type": "VdS Anerkennung"}), "missing"},
		{"insurance expires before deadline", req("insurance", true, map[string]any{"kind": "Betriebshaftpflicht", "minCoverageCents": float64(3e8)}), "expiring"},
		{"references enough", req("reference", true, map[string]any{"count": float64(2), "years": float64(3), "minValueCents": float64(5e6), "trade": "Brandschutz"}), "ok"},
		{"references short", req("reference", true, map[string]any{"count": float64(3), "years": float64(3), "minValueCents": float64(5e6)}), "missing"},
		{"turnover below in one year", req("turnover", true, map[string]any{"minAnnualCents": float64(5e7), "years": float64(3)}), "missing"},
		{"turnover ok", req("turnover", true, map[string]any{"minAnnualCents": float64(3e7), "years": float64(3)}), "ok"},
		{"known form", req("form", true, map[string]any{"form": "eigenerklaerung"}), "ok"},
		{"unknown form", req("form", true, map[string]any{"form": "other"}), "unclear"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Evaluate([]Requirement{c.r}, v, &deadline, now)
			if got.Items[0].Status != c.want {
				t.Fatalf("status %s, want %s (detail %+v)", got.Items[0].Status, c.want, got.Items[0].Detail)
			}
		})
	}
}

func TestOverall(t *testing.T) {
	now := time.Now()
	v := Vault{Certificates: []api.Certificate{{Id: uuid.New(), Type: "DIN 14675"}}}
	ok := Requirement{ID: uuid.New(), Type: "certificate", Mandatory: true, Params: map[string]any{"type": "DIN 14675"}}
	optionalMissing := Requirement{ID: uuid.New(), Type: "certificate", Mandatory: false, Params: map[string]any{"type": "PQ-VOB"}}
	mandatoryMissing := Requirement{ID: uuid.New(), Type: "certificate", Mandatory: true, Params: map[string]any{"type": "PQ-VOB"}}
	unclear := Requirement{ID: uuid.New(), Type: "other", Mandatory: true}
	if got := Evaluate(nil, v, nil, now).Overall; got != "no_requirements" {
		t.Errorf("empty: %s", got)
	}
	if got := Evaluate([]Requirement{ok, optionalMissing}, v, nil, now).Overall; got != "ready" {
		t.Errorf("optional gap must not block: %s", got)
	}
	if got := Evaluate([]Requirement{ok, unclear}, v, nil, now).Overall; got != "cannot_assess" {
		t.Errorf("unclear: %s", got)
	}
	if got := Evaluate([]Requirement{ok, unclear, mandatoryMissing}, v, nil, now).Overall; got != "gaps" {
		t.Errorf("gaps: %s", got)
	}
}

func TestLibraryEvidence(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	deadline := now.AddDate(0, 1, 0)
	ins, ref := uuid.New(), uuid.New()
	v := Vault{Library: library.Evidence{
		Certificates:  []api.Certificate{{Id: ins, Type: "Betriebshaftpflicht", ValidTo: d(now.AddDate(2, 0, 0))}},
		References:    []api.Reference{{Id: ref, ProjectName: "BMA Feuerwache", Client: "Stadt", Trade: "Brandschutz", ValueCents: i64(9000000), FinishedOn: d(now.AddDate(0, -3, 0))}},
		CoverageCents: map[uuid.UUID]int64{ins: 200000000},
		Sources:       map[uuid.UUID]api.Source{ins: {Filename: "Police.pdf", Page: 2}, ref: {Filename: "Referenz.pdf", Page: 1}},
	}}
	reqs := []Requirement{
		{ID: uuid.New(), Type: "insurance", Mandatory: true, Params: map[string]any{"minCoverageCents": float64(300000000)}},
		{ID: uuid.New(), Type: "insurance", Mandatory: true, Params: map[string]any{"minCoverageCents": float64(100000000)}},
		{ID: uuid.New(), Type: "reference", Mandatory: true, Params: map[string]any{"count": float64(1), "trade": "Brandschutz"}},
	}
	c := Evaluate(reqs, v, &deadline, now)
	if c.Items[0].Status != "missing" || c.Items[0].Detail.Key != "detail.coverage_below" {
		t.Errorf("coverage below minimum: %+v", c.Items[0])
	}
	if c.Items[1].Status != "ok" || c.Items[1].Detail.Key != "detail.coverage_ok" {
		t.Errorf("coverage sufficient: %+v", c.Items[1])
	}
	ev := (*c.Items[2].Evidence)[0]
	if c.Items[2].Status != "ok" || ev.Kind != "document" || ev.Source.Filename != "Referenz.pdf" {
		t.Errorf("reference from library: %+v", c.Items[2])
	}
}
