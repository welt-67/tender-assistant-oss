package scan

import (
	"reflect"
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
