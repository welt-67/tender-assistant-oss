package llm

import (
	"regexp"
	"strings"
	"time"
)

type companyLine struct {
	page      int
	text, low string
}

var (
	reCPV      = regexp.MustCompile(`\b\d{8}(?:-\d)?\b`)
	reYearAmt  = regexp.MustCompile(`(?i)umsatz\D*(\d{4})\D`)
	reLabelVal = regexp.MustCompile(`^[^:]{2,60}:\s*(.+)$`)
)

func labelValue(line string) string {
	if m := reLabelVal.FindStringSubmatch(line); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func isoDate(rfc string) string {
	t, err := time.Parse(time.RFC3339, rfc)
	if err != nil {
		return ""
	}
	return t.Format("2006-01-02")
}

func firstDate(line string) string {
	if ds := parseDates(line); len(ds) > 0 {
		return isoDate(ds[0])
	}
	return ""
}

func mockCompanyLines(input string) []companyLine {
	var out []companyLine
	locs := PageMarker.FindAllStringSubmatchIndex(input, -1)
	for i, loc := range locs {
		page := atoiDE(input[loc[2]:loc[3]])
		end := len(input)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		for _, raw := range strings.Split(input[loc[1]:end], "\n") {
			if l := strings.TrimSpace(raw); l != "" {
				out = append(out, companyLine{page, l, strings.ToLower(l)})
			}
		}
	}
	return out
}

func hasAny(s string, subs ...string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

func certType(l companyLine) string {
	if m := reDIN.FindString(l.text); m != "" {
		return m
	}
	switch {
	case strings.Contains(l.low, "unbedenklichkeitsbescheinigung") && hasAny(l.low, "krankenkasse", "sozialversicherung"):
		return "Unbedenklichkeitsbescheinigung Krankenkasse"
	case strings.Contains(l.low, "unbedenklichkeitsbescheinigung") && strings.Contains(l.low, "berufsgenossenschaft"):
		return "Unbedenklichkeitsbescheinigung Berufsgenossenschaft"
	case strings.Contains(l.low, "unbedenklichkeitsbescheinigung"):
		return "Unbedenklichkeitsbescheinigung Finanzamt"
	case strings.Contains(l.low, "handwerksrolle"):
		return "Handwerksrolle"
	case hasAny(l.low, "präqualifikation", "pq-vob"):
		return "PQ-VOB"
	case strings.Contains(l.low, "vds"):
		return "VdS-Anerkennung"
	}
	return ""
}

func mockCompany(input string) []mockFact {
	lines := mockCompanyLines(input)
	facts := []mockFact{}
	if len(lines) == 0 {
		return facts
	}
	head := ""
	for i := 0; i < len(lines) && i < 6; i++ {
		head += " " + lines[i].low
	}
	all := strings.ToLower(input)
	kind := ""
	switch {
	case hasAny(head, "angebotsschreiben", "unser angebot", "angebot zur ausschreibung", "angebot für") || strings.Contains(all, "angebotssumme"):
		kind = "past_bid"
	case hasAny(head, "referenzschreiben", "referenzbescheinigung", "leistungsbescheinigung", "referenz"):
		kind = "reference"
	case hasAny(head, "versicherungsbestätigung", "versicherungsbescheinigung", "versicherungsnachweis"):
		kind = "insurance"
	case hasAny(head, "handelsregister", "stammdaten", "unternehmensprofil"):
	case hasAny(head, "zertifikat", "bescheinigung", "anerkennung", "eintragung", "urkunde"):
		kind = "certificate"
	}

	v := map[string]any{}
	var anchor *companyLine
	setAnchor := func(l companyLine) {
		if anchor == nil {
			a := l
			anchor = &a
		}
	}
	for _, l := range lines {
		val := labelValue(l.text)
		switch {
		case hasAny(l.low, "gültig bis", "gültigkeit bis", "befristet bis", "versicherungszeitraum", "laufzeit bis"):
			if ds := parseDates(l.text); len(ds) > 0 {
				v["validTo"] = isoDate(ds[len(ds)-1])
			}
		case hasAny(l.low, "gültig ab", "tag der eintragung", "ausgestellt am", "ausstellungsdatum"):
			if d := firstDate(l.text); d != "" && v["validFrom"] == nil {
				v["validFrom"] = d
			}
		}
		switch {
		case hasAny(l.low, "zertifizierungsstelle:", "aussteller:", "ausgestellt von:", "ausstellende stelle:"):
			v["issuer"] = val
		case strings.HasPrefix(l.low, "versicherer:"):
			v["insurer"] = val
		case strings.HasPrefix(l.low, "auftraggeber:") || strings.HasPrefix(l.low, "vergabestelle:"):
			v["client"] = val
		case hasAny(l.low, "bauvorhaben:", "projekt:", "leistung:", "maßnahme:", "betreff:"):
			if _, ok := v["projectName"]; !ok {
				v["projectName"] = val
				if kind == "reference" || kind == "past_bid" {
					setAnchor(l)
				}
			}
		case strings.HasPrefix(l.low, "gewerk:"):
			v["trade"] = val
		case strings.HasPrefix(l.low, "cpv"):
			v["cpv"] = reCPV.FindAllString(l.text, -1)
		}
		if hasAny(l.low, "deckungssumme", "versicherungssumme") {
			if c, ok := parseMoneyCents(l.text); ok && v["coverageCents"] == nil {
				v["coverageCents"] = c
				if kind == "insurance" {
					setAnchor(l)
				}
			}
		}
		if hasAny(l.low, "auftragswert", "auftragssumme", "abrechnungssumme", "angebotssumme") {
			if c, ok := parseMoneyCents(l.text); ok {
				v["valueCents"] = c
			}
		}
		if hasAny(l.low, "fertigstellung", "abnahme am", "abnahme:", "ausführungszeitraum") {
			if ds := parseDates(l.text); len(ds) > 0 {
				v["finishedOn"] = isoDate(ds[len(ds)-1])
			}
		}
		if hasAny(l.low, "abgegeben am", "angebotsdatum", "datum des angebots") {
			if d := firstDate(l.text); d != "" {
				v["submittedOn"] = d
			}
		}
		if kind == "certificate" {
			if t := certType(l); t != "" {
				if _, ok := v["type"]; !ok {
					v["type"] = t
					setAnchor(l)
				}
			}
		}
		if m := reYearAmt.FindStringSubmatch(l.text); m != nil {
			if c, ok := parseMoneyCents(l.text); ok {
				facts = append(facts, mockFact{Kind: "turnover", Value: map[string]any{"year": atoiDE(m[1]), "amountCents": c},
					Page: l.page, Quote: l.text, Confidence: 0.8})
			}
		}
	}
	if c := mockCompanyFact(lines, head); c != nil {
		facts = append(facts, *c)
	}
	if kind == "" {
		return facts
	}
	if anchor == nil {
		anchor = &lines[0]
	}
	pick := func(keys ...string) map[string]any {
		out := map[string]any{}
		for _, k := range keys {
			if x, ok := v[k]; ok && x != "" {
				out[k] = x
			}
		}
		return out
	}
	var value map[string]any
	switch kind {
	case "certificate":
		value = pick("type", "issuer", "validFrom", "validTo")
	case "insurance":
		value = pick("insurer", "coverageCents", "validTo")
		value["kind"] = "Betriebshaftpflicht"
	case "reference":
		value = pick("projectName", "client", "trade", "valueCents", "finishedOn")
		if _, ok := value["trade"]; !ok && hasAny(all, "brandmelde", "brandschutz", "rauchabzug", "sprinkler") {
			value["trade"] = "Brandschutz"
		}
	case "past_bid":
		value = pick("valueCents", "submittedOn", "cpv")
		if p, ok := v["projectName"]; ok {
			value["title"] = p
		}
		if c, ok := v["client"]; ok {
			value["buyer"] = c
		}
	}
	return append(facts, mockFact{Kind: kind, Value: value, Page: anchor.page, Quote: anchor.text, Confidence: 0.85})
}

var (
	reHRB        = regexp.MustCompile(`\bHR[AB]\s*\d+(?:\s*[A-Z])?\b`)
	reAddress    = regexp.MustCompile(`^(.+?),\s*(\d{5})\s+(.+)$`)
	reInt        = regexp.MustCompile(`\d+`)
	reFirmaLabel = regexp.MustCompile(`^(?:\d+\.\s*)?firma:`)
	reCourt      = regexp.MustCompile(`(?i)handelsregister [ab] des (.+)$`)
	reLegalForm  = regexp.MustCompile(`\b(GmbH & Co\. KG|GmbH|UG|AG|KG|OHG|GbR|e\.K\.)$`)
)

var legalForms = map[string]string{"gesellschaft mit beschränkter haftung": "GmbH", "aktiengesellschaft": "AG",
	"kommanditgesellschaft": "KG", "eingetragener kaufmann": "e.K."}

func mockCompanyFact(lines []companyLine, head string) *mockFact {
	if !hasAny(head, "handelsregister", "stammdaten", "unternehmensprofil") {
		return nil
	}
	v := map[string]any{}
	var anchor *companyLine
	use := func(l companyLine) {
		if anchor == nil {
			a := l
			anchor = &a
		}
	}
	for i, l := range lines {
		val := labelValue(l.text)
		switch {
		case reFirmaLabel.MatchString(l.low) && v["name"] == nil && val != "":
			v["name"] = val
			use(l)
		case i < 3 && v["name"] == nil && reLegalForm.MatchString(l.text) && !strings.Contains(l.text, ":"):
			v["name"] = l.text
		case hasAny(l.low, "anschrift:") && v["street"] == nil:
			addr := l.text[strings.LastIndex(strings.ToLower(l.text), "anschrift:")+len("anschrift:"):]
			if m := reAddress.FindStringSubmatch(strings.TrimSpace(addr)); m != nil {
				v["street"], v["zip"], v["city"] = m[1], m[2], m[3]
				use(l)
			}
		case strings.HasPrefix(l.low, "umsatzsteuer-identifikationsnummer") || strings.HasPrefix(l.low, "ust-idnr"):
			v["vatId"] = val
			use(l)
		case strings.HasPrefix(l.low, "steuernummer:"):
			v["taxNumber"] = val
		case strings.HasPrefix(l.low, "beschäftigte:") || strings.HasPrefix(l.low, "mitarbeiter:"):
			if m := reInt.FindString(val); m != "" {
				v["employees"] = atoiDE(m)
			}
		case strings.HasPrefix(l.low, "ansprechpartner"):
			for _, part := range strings.Split(val, ",") {
				part = strings.TrimSpace(part)
				switch {
				case strings.Contains(part, "@"):
					v["contactEmail"] = part
				case reInt.MatchString(part):
					v["contactPhone"] = part
				case v["contactName"] == nil:
					v["contactName"] = part
				}
			}
		}
		if m := reHRB.FindString(l.text); m != "" && v["registerNumber"] == nil {
			v["registerNumber"] = m
			if strings.HasPrefix(l.low, "registergericht:") {
				if court := strings.TrimSpace(strings.Split(val, ",")[0]); court != "" {
					v["registerCourt"] = court
				}
			}
			use(l)
		}
		if m := reCourt.FindStringSubmatch(l.text); m != nil && v["registerCourt"] == nil {
			v["registerCourt"] = strings.TrimSpace(m[1])
		}
		if strings.Contains(l.low, "rechtsform:") {
			for long, short := range legalForms {
				if strings.Contains(l.low, long) {
					v["legalForm"] = short
				}
			}
		}
	}
	if name, ok := v["name"].(string); ok && v["legalForm"] == nil {
		if m := reLegalForm.FindString(name); m != "" {
			v["legalForm"] = m
		}
	}
	if len(v) == 0 {
		return nil
	}
	if anchor == nil {
		anchor = &lines[0]
	}
	return &mockFact{Kind: "company", Value: v, Page: anchor.page, Quote: anchor.text, Confidence: 0.85}
}
