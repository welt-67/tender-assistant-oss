package forms

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"github.com/welt-67/tender-assistant/internal/api"
)

func documentXML(t *testing.T, docx []byte) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			// must be well-formed XML or Word refuses to open it
			dec := xml.NewDecoder(bytes.NewReader(b))
			for {
				if _, err := dec.Token(); err == io.EOF {
					break
				} else if err != nil {
					t.Fatalf("invalid XML: %v", err)
				}
			}
			return string(b)
		}
	}
	t.Fatal("no word/document.xml")
	return ""
}

func TestEigenerklaerungPrefillAndMissing(t *testing.T) {
	s := func(v string) *string { return &v }
	c := api.Company{Name: "Muster & Söhne GmbH", Street: s("Weg 1"), Zip: s("50667"), City: s("Köln")}
	b, err := Render("de", api.Eigenerklaerung, Tender{Title: "BMA <Schule>", Buyer: "Stadt", SourceID: "X-1"}, c, nil)
	if err != nil {
		t.Fatal(err)
	}
	x := documentXML(t, b)
	for _, want := range []string{"Muster &amp; Söhne GmbH", "BMA &lt;Schule&gt;", "Weg 1, 50667 Köln", "[fehlt – bitte ergänzen]", "ENTWURF", "☐"} {
		if !strings.Contains(x, want) {
			t.Errorf("document lacks %q", want)
		}
	}
	miss := MissingFields(api.Eigenerklaerung, c, nil)
	if len(miss) == 0 || miss[0] != "vault.company.registerNumber" {
		t.Errorf("missing fields: %v", miss)
	}
}

func TestReferenzlisteOnlySharesApproved(t *testing.T) {
	yes, no := true, false
	refs := []api.Reference{{ProjectName: "Öffentlich", Client: "A", Trade: "Brandschutz", ApprovedForSharing: &yes},
		{ProjectName: "Geheim", Client: "B", Trade: "Brandschutz", ApprovedForSharing: &no}}
	b, err := Render("de", api.Referenzliste, Tender{}, api.Company{Name: "X"}, refs)
	if err != nil {
		t.Fatal(err)
	}
	x := documentXML(t, b)
	if !strings.Contains(x, "Öffentlich") || strings.Contains(x, "Geheim") {
		t.Error("only references approved for sharing may appear")
	}
}

func TestEuro(t *testing.T) {
	for in, want := range map[int64]string{0: "0,00 €", 5: "0,05 €", 123456789: "1.234.567,89 €", 100000: "1.000,00 €"} {
		if got := Euro(in); got != want {
			t.Errorf("Euro(%d) = %q, want %q", in, got, want)
		}
	}
}
