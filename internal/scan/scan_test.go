package scan

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/library"
)

func TestRequiredProofs(t *testing.T) {
	got := RequiredProofs("Neuerrichtung einer BMA nach DIN 14675 und DIN VDE 0833, Sprinkler nach VdS CEA 4001")
	if !reflect.DeepEqual(got, []string{"DIN 14675", "VdS-Anerkennung"}) {
		t.Errorf("got %v", got)
	}
}

func TestHints(t *testing.T) {
	now := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	libID := uuid.New()
	p := Proofs{
		Certificates: []api.Certificate{{Id: uuid.New(), Type: "DIN 14675", ValidTo: &openapi_types.Date{Time: now.AddDate(0, -1, 0)}}},
		Library: library.Evidence{
			Certificates: []api.Certificate{{Id: libID, Type: "DIN-14675", ValidTo: &openapi_types.Date{Time: now.AddDate(1, 0, 0)}}},
			Sources:      map[uuid.UUID]api.Source{libID: {Filename: "Zertifikat.pdf", Page: 1}},
		},
	}
	h := Hints([]string{"DIN 14675", "PQ-VOB"}, p, now)
	if h[0].Status != "available" || h[0].Evidence.Kind != "document" || h[0].Evidence.Source.Filename != "Zertifikat.pdf" {
		t.Errorf("newer library certificate must win over the expired vault one: %+v", h[0])
	}
	if h[1].Status != "missing" || h[1].Evidence != nil {
		t.Errorf("missing proof: %+v", h[1])
	}
}

func TestRequiredProofsAllKinds(t *testing.T) {
	got := RequiredProofs("BMA nach DIN 14675 und DIN EN 12101-2, nochmals DIN 14675; Eintragung in die Handwerksrolle; Präqualifikation oder PQ-VOB; VDS")
	want := []string{"DIN 14675", "DIN EN 12101-2", "Handwerksrolle", "PQ-VOB", "VdS-Anerkennung"}
	if !reflect.DeepEqual(slices.Sorted(slices.Values(got)), want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := RequiredProofs("Nachweis über pq-vob"); !reflect.DeepEqual(got, []string{"PQ-VOB"}) {
		t.Errorf("PQ-VOB alone: %v", got)
	}
	if got := RequiredProofs("Unterhaltsreinigung"); len(got) != 0 {
		t.Errorf("no proofs: %v", got)
	}
}

func TestHintsPickLongestValidCertificate(t *testing.T) {
	now := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	date := func(d time.Time) *openapi_types.Date { return &openapi_types.Date{Time: d} }
	soon, later, unlimited := uuid.New(), uuid.New(), uuid.New()
	p := Proofs{Certificates: []api.Certificate{
		{Id: soon, Type: "VdS-Anerkennung", ValidTo: date(now.AddDate(0, 1, 0))},
		{Id: later, Type: "VdS-Anerkennung", ValidTo: date(now.AddDate(1, 0, 0))},
		{Id: uuid.New(), Type: "VdS-Anerkennung", ValidTo: date(now.AddDate(0, 2, 0))},
	}}
	h := Hints([]string{"VdS-Anerkennung"}, p, now)
	if h[0].Status != "available" || h[0].Evidence.Kind != "certificate" || h[0].Evidence.Id != later.String() || h[0].Evidence.Label != "VdS-Anerkennung" {
		t.Errorf("the certificate valid longest must win: %+v", h[0].Evidence)
	}
	p.Certificates = append(p.Certificates, api.Certificate{Id: unlimited, Type: "VdS-Anerkennung"})
	if h := Hints([]string{"VdS-Anerkennung"}, p, now); h[0].Evidence.Id != unlimited.String() {
		t.Errorf("a certificate without end date must win: %+v", h[0].Evidence)
	}
	p.Certificates = []api.Certificate{{Id: unlimited, Type: "VdS-Anerkennung"}, {Id: later, Type: "VdS-Anerkennung", ValidTo: date(now.AddDate(5, 0, 0))}}
	if h := Hints([]string{"VdS-Anerkennung"}, p, now); h[0].Evidence.Id != unlimited.String() {
		t.Errorf("an end date must not replace a certificate without one: %+v", h[0].Evidence)
	}
	p.Certificates = []api.Certificate{{Id: soon, Type: "VdS-Anerkennung", ValidTo: date(now)}}
	if h := Hints([]string{"VdS-Anerkennung"}, p, now); h[0].Status != "available" {
		t.Errorf("a certificate valid until today is not expired yet: %+v", h[0])
	}
	if h := Hints(nil, p, now); h == nil || len(h) != 0 {
		t.Errorf("no required proofs gives an empty list, not null: %#v", h)
	}
	if h := Hints([]string{"VdS-Anerkennung"}, Proofs{}, now); (*h[0].Label.Params)["type"] != "VdS-Anerkennung" || h[0].Label.Key != "req.certificate" {
		t.Errorf("label: %+v", h[0].Label)
	}
}
