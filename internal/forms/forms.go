package forms

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/i18n"
)

type Tender struct {
	Title    string
	Buyer    string
	SourceID string
}

func MissingFields(kind api.FormKind, c api.Company, refs []api.Reference) []string {
	var miss []string
	empty := func(p *string) bool { return p == nil || strings.TrimSpace(*p) == "" }
	if kind == api.Eigenerklaerung {
		if strings.TrimSpace(c.Name) == "" {
			miss = append(miss, "vault.company.name")
		}
		if empty(c.Street) || empty(c.Zip) || empty(c.City) {
			miss = append(miss, "vault.company.address")
		}
		if empty(c.RegisterNumber) {
			miss = append(miss, "vault.company.registerNumber")
		}
		if empty(c.VatId) {
			miss = append(miss, "vault.company.vatId")
		}
		if c.Employees == nil {
			miss = append(miss, "vault.company.employees")
		}
		if c.Turnover == nil || len(*c.Turnover) == 0 {
			miss = append(miss, "vault.company.turnover")
		}
	}
	if kind == api.Referenzliste && len(shareable(refs)) == 0 {
		miss = append(miss, "vault.references.approved")
	}
	return miss
}

func shareable(refs []api.Reference) []api.Reference {
	var out []api.Reference
	for _, r := range refs {
		if r.ApprovedForSharing != nil && *r.ApprovedForSharing {
			out = append(out, r)
		}
	}
	return out
}

func Render(locale string, kind api.FormKind, t Tender, c api.Company, refs []api.Reference) ([]byte, error) {
	T := func(key string, p map[string]any) string { return i18n.T(locale, key, p) }
	or := func(p *string) string {
		if p == nil || strings.TrimSpace(*p) == "" {
			return T("form.missing", nil)
		}
		return *p
	}
	d := &doc{}
	d.para(T("form.draft_banner", nil), style{bold: true, color: "C00000"})
	switch kind {
	case api.Eigenerklaerung:
		d.heading(T("form.eigenerklaerung.title", nil))
	case api.Referenzliste:
		d.heading(T("form.referenzliste.title", nil))
	default:
		return nil, fmt.Errorf("forms: unknown kind %q", kind)
	}
	d.para(T("form.tender", map[string]any{"title": t.Title}), style{})
	d.para(T("form.buyer", map[string]any{"buyer": t.Buyer}), style{})
	d.para(T("form.reference_no", map[string]any{"id": t.SourceID}), style{})

	switch kind {
	case api.Eigenerklaerung:
		d.subheading(T("form.eigenerklaerung.company", nil))
		name := c.Name
		if strings.TrimSpace(name) == "" {
			name = T("form.missing", nil)
		}
		addr := T("form.missing", nil)
		if c.Street != nil && c.Zip != nil && c.City != nil && *c.Street != "" {
			addr = fmt.Sprintf("%s, %s %s", *c.Street, *c.Zip, *c.City)
		}
		register := T("form.missing", nil)
		if c.RegisterNumber != nil && *c.RegisterNumber != "" {
			register = strings.TrimSpace(or(c.RegisterCourt) + " " + *c.RegisterNumber)
		}
		employees := T("form.missing", nil)
		if c.Employees != nil {
			employees = fmt.Sprint(*c.Employees)
		}
		contact := or(c.ContactName)
		if c.ContactEmail != nil && *c.ContactEmail != "" {
			contact += ", " + *c.ContactEmail
		}
		d.table([][]string{
			{T("form.field.name", nil), name},
			{T("form.field.legal_form", nil), or(c.LegalForm)},
			{T("form.field.address", nil), addr},
			{T("form.field.register", nil), register},
			{T("form.field.vat_id", nil), or(c.VatId)},
			{T("form.field.employees", nil), employees},
			{T("form.field.contact", nil), contact},
		}, false)
		d.subheading(T("form.eigenerklaerung.turnover", nil))
		rows := [][]string{{T("form.turnover.year", nil), T("form.turnover.amount", nil)}}
		if c.Turnover != nil && len(*c.Turnover) > 0 {
			for _, ty := range *c.Turnover {
				rows = append(rows, []string{fmt.Sprint(ty.Year), Euro(ty.AmountCents)})
			}
		} else {
			rows = append(rows, []string{T("form.missing", nil), ""})
		}
		d.table(rows, true)
		d.subheading(T("form.eigenerklaerung.statements", nil))
		for _, k := range []string{"insolvency", "taxes", "register", "exclusion"} {
			d.para(T("form.statement."+k, nil), style{})
		}
		d.para("", style{})
		d.para(T("form.signature", nil), style{})
	case api.Referenzliste:
		d.para(T("form.referenzliste.intro", nil), style{})
		share := shareable(refs)
		if len(share) == 0 {
			d.para(T("form.ref.none", nil), style{color: "C00000"})
			break
		}
		rows := [][]string{{T("form.ref.project", nil), T("form.ref.client", nil), T("form.ref.trade", nil),
			T("form.ref.value", nil), T("form.ref.period", nil), T("form.ref.contact", nil)}}
		for _, r := range share {
			value := T("form.missing", nil)
			if r.ValueCents != nil {
				value = Euro(*r.ValueCents)
			}
			period := ""
			if r.StartedOn != nil {
				period = r.StartedOn.Format("01/2006")
			}
			if r.FinishedOn != nil {
				period += " – " + r.FinishedOn.Format("01/2006")
			}
			contact := T("form.ref.contact_hidden", nil)
			if r.Contact != nil && *r.Contact != "" {
				contact = *r.Contact
			}
			rows = append(rows, []string{r.ProjectName, r.Client, r.Trade, value, period, contact})
		}
		d.table(rows, true)
		d.para("", style{})
		d.para(T("form.signature", nil), style{})
	}
	return d.bytes()
}

func Euro(cents int64) string {
	neg := cents < 0
	if neg {
		cents = -cents
	}
	s := fmt.Sprint(cents / 100)
	var b strings.Builder
	for i, ch := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(ch)
	}
	out := fmt.Sprintf("%s,%02d €", b.String(), cents%100)
	if neg {
		out = "-" + out
	}
	return out
}

type style struct {
	bold  bool
	size  int
	color string
}

type doc struct{ body strings.Builder }

func esc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func run(text string, st style) string {
	var rpr strings.Builder
	if st.bold {
		rpr.WriteString(`<w:b/>`)
	}
	if st.color != "" {
		rpr.WriteString(`<w:color w:val="` + st.color + `"/>`)
	}
	if st.size > 0 {
		fmt.Fprintf(&rpr, `<w:sz w:val="%d"/>`, st.size)
	}
	return `<w:r><w:rPr>` + rpr.String() + `</w:rPr><w:t xml:space="preserve">` + esc(text) + `</w:t></w:r>`
}

func (d *doc) para(text string, st style) {
	d.body.WriteString(`<w:p>` + run(text, st) + `</w:p>`)
}

func (d *doc) heading(text string)    { d.para(text, style{bold: true, size: 32}) }
func (d *doc) subheading(text string) { d.para(text, style{bold: true, size: 26}) }

func (d *doc) table(rows [][]string, header bool) {
	d.body.WriteString(`<w:tbl><w:tblPr><w:tblStyle w:val="TableGrid"/><w:tblW w:w="5000" w:type="pct"/><w:tblBorders>`)
	for _, side := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		d.body.WriteString(`<w:` + side + ` w:val="single" w:sz="4" w:space="0" w:color="999999"/>`)
	}
	d.body.WriteString(`</w:tblBorders></w:tblPr>`)
	for i, row := range rows {
		d.body.WriteString(`<w:tr>`)
		for _, cell := range row {
			d.body.WriteString(`<w:tc><w:p>` + run(cell, style{bold: header && i == 0}) + `</w:p></w:tc>`)
		}
		d.body.WriteString(`</w:tr>`)
	}
	d.body.WriteString(`</w:tbl><w:p/>`)
}

func (d *doc) bytes() ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	files := []struct{ name, body string }{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` + d.body.String() +
			`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1134" w:right="1134" w:bottom="1134" w:left="1134" w:header="709" w:footer="709" w:gutter="0"/></w:sectPr></w:body></w:document>`},
	}
	for _, f := range files {
		w, err := z.Create(f.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(f.body)); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
