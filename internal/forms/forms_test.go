package forms

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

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

func texts(t *testing.T, docx []byte) []string {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(documentXML(t, docx)))
	var out []string
	inText := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			if e.Name.Local == "t" {
				inText = true
				out = append(out, "")
			}
		case xml.EndElement:
			inText = false
		case xml.CharData:
			if inText {
				out[len(out)-1] += string(e)
			}
		}
	}
}

func followedBy(all []string, label, value string) bool {
	for i := 0; i+1 < len(all); i++ {
		if all[i] == label && all[i+1] == value {
			return true
		}
	}
	return false
}

func TestEigenerklaerungFullCompany(t *testing.T) {
	s := func(v string) *string { return &v }
	n := 14
	turnover := []api.TurnoverYear{{Year: 2025, AmountCents: 124000000}, {Year: 2024, AmountCents: 112000050}}
	c := api.Company{Name: "Muster Brandschutz GmbH", LegalForm: s("GmbH"), Street: s("Beispielweg 12"), Zip: s("50667"), City: s("Köln"),
		RegisterCourt: s("Amtsgericht Köln"), RegisterNumber: s("HRB 1234"), VatId: s("DE123456789"), Employees: &n, Turnover: &turnover,
		ContactName: s("Erika Muster"), ContactEmail: s("buero@muster.example")}
	b, err := Render("de", api.Eigenerklaerung, Tender{Title: "BMA Schule", Buyer: "Stadt Rheinfeld", SourceID: "DEMO-1"}, c, nil)
	if err != nil {
		t.Fatal(err)
	}
	all := texts(t, b)
	for _, pair := range [][2]string{
		{"Firma", "Muster Brandschutz GmbH"}, {"Rechtsform", "GmbH"}, {"Anschrift", "Beispielweg 12, 50667 Köln"},
		{"Handelsregister", "Amtsgericht Köln HRB 1234"}, {"USt-IdNr.", "DE123456789"}, {"Beschäftigte (Jahresdurchschnitt)", "14"},
		{"Ansprechpartner", "Erika Muster, buero@muster.example"}, {"2025", "1.240.000,00 €"}, {"2024", "1.120.000,50 €"},
	} {
		if !followedBy(all, pair[0], pair[1]) {
			t.Errorf("row %q = %q missing in %q", pair[0], pair[1], all)
		}
	}
	for _, want := range []string{"Vergabeverfahren: BMA Schule", "Auftraggeber: Stadt Rheinfeld", "Vergabenummer: DEMO-1", "Eigenerklärung zur Eignung"} {
		if !slices.Contains(all, want) {
			t.Errorf("missing %q", want)
		}
	}
	if slices.Contains(all, "[fehlt – bitte ergänzen]") {
		t.Errorf("a complete company has no gaps: %q", all)
	}
	if miss := MissingFields(api.Eigenerklaerung, c, nil); len(miss) != 0 {
		t.Errorf("complete company: %v", miss)
	}
	if miss := MissingFields(api.Referenzliste, c, nil); !slices.Equal(miss, []string{"vault.references.approved"}) {
		t.Errorf("reference list only needs approved references: %v", miss)
	}
}

func TestEigenerklaerungGaps(t *testing.T) {
	s := func(v string) *string { return &v }
	c := api.Company{Name: " ", Street: s(""), Zip: s("50667"), City: s("Köln"), RegisterNumber: s("HRB 1"), VatId: s(" "),
		ContactEmail: s("a@b.example"), Turnover: &[]api.TurnoverYear{}}
	got := MissingFields(api.Eigenerklaerung, c, nil)
	want := []string{"vault.company.name", "vault.company.address", "vault.company.vatId", "vault.company.employees", "vault.company.turnover"}
	if !slices.Equal(got, want) {
		t.Errorf("missing %v, want %v", got, want)
	}
	for _, partial := range []api.Company{{Name: "X", Street: s("Weg 1"), City: s("Köln")}, {Name: "X", Street: s("Weg 1"), Zip: s("1")}} {
		if miss := MissingFields(api.Eigenerklaerung, partial, nil); !slices.Contains(miss, "vault.company.address") {
			t.Errorf("an address needs street, zip and city: %v", miss)
		}
	}
	b, err := Render("de", api.Eigenerklaerung, Tender{}, c, nil)
	if err != nil {
		t.Fatal(err)
	}
	all := texts(t, b)
	for _, pair := range [][2]string{
		{"Firma", "[fehlt – bitte ergänzen]"}, {"Anschrift", "[fehlt – bitte ergänzen]"}, {"Handelsregister", "[fehlt – bitte ergänzen] HRB 1"},
		{"USt-IdNr.", "[fehlt – bitte ergänzen]"}, {"Ansprechpartner", "[fehlt – bitte ergänzen], a@b.example"}, {"Umsatz (netto)", "[fehlt – bitte ergänzen]"},
	} {
		if !followedBy(all, pair[0], pair[1]) {
			t.Errorf("row %q = %q missing in %q", pair[0], pair[1], all)
		}
	}
}

func TestReferenzlisteRows(t *testing.T) {
	yes := true
	v := int64(18500000)
	contact := "Herr Beispiel, 0221 1"
	start := openapi_types.Date{Time: time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)}
	end := openapi_types.Date{Time: time.Date(2024, 11, 30, 0, 0, 0, 0, time.UTC)}
	refs := []api.Reference{
		{ProjectName: "BMA Grundschule", Client: "Gemeinde A", Trade: "Brandschutz", ValueCents: &v, StartedOn: &start, FinishedOn: &end,
			Contact: &contact, ApprovedForSharing: &yes},
		{ProjectName: "RWA Halle", Client: "Stadt B", Trade: "Brandschutz", FinishedOn: &end, ApprovedForSharing: &yes},
	}
	if miss := MissingFields(api.Referenzliste, api.Company{}, refs); len(miss) != 0 {
		t.Errorf("approved references are enough: %v", miss)
	}
	b, err := Render("de", api.Referenzliste, Tender{}, api.Company{}, refs)
	if err != nil {
		t.Fatal(err)
	}
	all := texts(t, b)
	wantRows := [][]string{
		{"BMA Grundschule", "Gemeinde A", "Brandschutz", "185.000,00 €", "03/2024 – 11/2024", "Herr Beispiel, 0221 1"},
		{"RWA Halle", "Stadt B", "Brandschutz", "[fehlt – bitte ergänzen]", " – 11/2024", "auf Anfrage"},
	}
	for _, row := range wantRows {
		i := slices.Index(all, row[0])
		if i < 0 || i+len(row) > len(all) || !slices.Equal(all[i:i+len(row)], row) {
			t.Errorf("row %q not found in %q", row, all)
		}
	}
	none, err := Render("de", api.Referenzliste, Tender{}, api.Company{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if all := texts(t, none); !slices.Contains(all, "Keine freigegebenen Referenzen im Nachweis-Tresor.") || slices.Contains(all, "Bauvorhaben") {
		t.Errorf("without approved references: %q", all)
	}
	if _, err := Render("de", api.FormKind("angebot"), Tender{}, api.Company{}, nil); err == nil {
		t.Error("unknown form kind must fail")
	}
}

func TestEuroNegativeAndThousands(t *testing.T) {
	for in, want := range map[int64]string{-123456: "-1.234,56 €", 99999: "999,99 €", 100000000: "1.000.000,00 €", -5: "-0,05 €"} {
		if got := Euro(in); got != want {
			t.Errorf("Euro(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestDraftStyling(t *testing.T) {
	b, err := Render("de", api.Referenzliste, Tender{}, api.Company{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	x := documentXML(t, b)
	if !strings.Contains(x, `<w:r><w:rPr><w:b/><w:color w:val="C00000"/></w:rPr><w:t xml:space="preserve">ENTWURF`) {
		t.Error("the draft banner must be bold and red")
	}
	if !strings.Contains(x, `<w:rPr><w:b/><w:sz w:val="32"/></w:rPr><w:t xml:space="preserve">Referenzliste</w:t>`) {
		t.Error("the title must be a bold 16 pt heading")
	}
	if !strings.Contains(x, `<w:rPr><w:color w:val="C00000"/></w:rPr><w:t xml:space="preserve">Keine freigegebenen`) {
		t.Error("the missing references note must be red")
	}
}

func TestTableHeaderBoldAndPartialAddress(t *testing.T) {
	yes := true
	b, err := Render("de", api.Referenzliste, Tender{}, api.Company{}, []api.Reference{{ProjectName: "BMA Schule", ApprovedForSharing: &yes}})
	if err != nil {
		t.Fatal(err)
	}
	x := documentXML(t, b)
	if !strings.Contains(x, `<w:rPr><w:b/></w:rPr><w:t xml:space="preserve">Bauvorhaben</w:t>`) ||
		!strings.Contains(x, `<w:rPr></w:rPr><w:t xml:space="preserve">BMA Schule</w:t>`) {
		t.Error("only the header row of a table is bold")
	}
	s := func(v string) *string { return &v }
	for _, c := range []api.Company{{Name: "X", Street: s("Weg 1"), Zip: s("1")}, {Name: "X", Street: s("Weg 1"), City: s("Köln")},
		{Name: "X", Zip: s("1"), City: s("Köln")}, {Name: "X", Street: s(""), Zip: s("1"), City: s("Köln")}} {
		b, err := Render("de", api.Eigenerklaerung, Tender{}, c, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !followedBy(texts(t, b), "Anschrift", "[fehlt – bitte ergänzen]") {
			t.Errorf("incomplete address %+v must show as missing", c)
		}
	}
}
