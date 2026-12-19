package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Mock struct{}

const MockModel = "mock-extractor-1"

func (Mock) Name() string { return "mock" }

func (Mock) Complete(_ context.Context, req Request) (Response, error) {
	var out any
	switch req.Task {
	case "extract_facts":
		out = map[string]any{"facts": mockExtract(req.Input)}
	case "extract_company_facts":
		out = map[string]any{"facts": mockCompany(req.Input)}
	case "chat_summary":
		lines := strings.Split(strings.TrimSpace(req.Input), "\n")
		if len(lines) > 12 {
			lines = lines[len(lines)-12:]
		}
		text := strings.Join(lines, "\n")
		return Response{Output: text, Model: MockModel, TokensIn: EstimateTokens(req.Input), TokensOut: EstimateTokens(text)}, nil
	default:
		return Response{}, fmt.Errorf("mock: unknown task %q", req.Task)
	}
	b, _ := json.Marshal(out)
	return Response{Output: string(b), Model: MockModel,
		TokensIn: EstimateTokens(req.System + req.Input), TokensOut: EstimateTokens(string(b))}, nil
}

var PageMarker = regexp.MustCompile(`(?m)^<<<SEITE (\d+)>>>\s*$`)

type mockFact struct {
	Kind       string         `json:"kind"`
	Value      map[string]any `json:"value"`
	Page       int            `json:"page"`
	Quote      string         `json:"quote"`
	Confidence float64        `json:"confidence"`
}

var (
	reDate      = regexp.MustCompile(`(\d{1,2})\.(\d{1,2})\.(\d{4})(?:,?\s*(?:um\s*)?(\d{1,2}):(\d{2})\s*Uhr)?`)
	reMoney     = regexp.MustCompile(`(\d{1,3}(?:\.\d{3})+|\d+)(?:,(\d{2}))?\s*(?:EUR|€|Euro)`)
	rePercent   = regexp.MustCompile(`(\d+(?:,\d+)?)\s*(?:%|Prozent)`)
	reCount     = regexp.MustCompile(`(?i)(?:mindestens|mind\.)\s+(\d+|eine|zwei|drei|vier|fünf)\s+(?:vergleichbare\s+)?Referenz`)
	reYears     = regexp.MustCompile(`(?i)(?:letzten|vergangenen)\s+(\d+|zwei|drei|vier|fünf)\s+(?:Jahre|Kalenderjahre|Geschäftsjahre)`)
	reWarranty  = regexp.MustCompile(`(?i)(\d+|zwei|drei|vier|fünf)\s+Jahre`)
	reAward     = regexp.MustCompile(`([A-ZÄÖÜ][\wäöüß\- ]+?)\s+(\d+)\s*%`)
	reDIN       = regexp.MustCompile(`DIN(?: EN)? \d{3,5}(?:-\d+)?`)
	reFormblatt = regexp.MustCompile(`(?i)Formblatt\s+[\w\.]+`)
)

var numberWords = map[string]int{"eine": 1, "zwei": 2, "drei": 3, "vier": 4, "fünf": 5}

func atoiDE(s string) int {
	if n, ok := numberWords[strings.ToLower(s)]; ok {
		return n
	}
	n, _ := strconv.Atoi(s)
	return n
}

var berlin = func() *time.Location {
	l, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return time.FixedZone("CET", 3600)
	}
	return l
}()

func parseDates(s string) []string {
	var out []string
	for _, m := range reDate.FindAllStringSubmatch(s, -1) {
		d, mo, y := atoiDE(m[1]), atoiDE(m[2]), atoiDE(m[3])
		h, mi := 0, 0
		if m[4] != "" {
			h, mi = atoiDE(m[4]), atoiDE(m[5])
		} else {
			h, mi = 23, 59
		}
		out = append(out, time.Date(y, time.Month(mo), d, h, mi, 0, 0, berlin).Format(time.RFC3339))
	}
	return out
}

func parseMoneyCents(s string) (int64, bool) {
	m := reMoney.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	euros, _ := strconv.ParseInt(strings.ReplaceAll(m[1], ".", ""), 10, 64)
	cents := euros * 100
	if m[2] != "" {
		c, _ := strconv.ParseInt(m[2], 10, 64)
		cents += c
	}
	return cents, true
}

func optional(line string) bool {
	l := strings.ToLower(line)
	return strings.Contains(l, " kann ") || strings.Contains(l, "optional") || strings.Contains(l, "wünschenswert") ||
		strings.Contains(l, "ersetzt werden")
}

func mockExtract(input string) []mockFact {
	facts := []mockFact{}
	locs := PageMarker.FindAllStringSubmatchIndex(input, -1)
	for i, loc := range locs {
		page := atoiDE(input[loc[2]:loc[3]])
		end := len(input)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		for _, raw := range strings.Split(input[loc[1]:end], "\n") {
			line := strings.TrimSpace(raw)
			if line == "" {
				continue
			}
			facts = append(facts, mockLine(line, page)...)
		}
	}
	return facts
}

func mockLine(line string, page int) []mockFact {
	l := strings.ToLower(line)
	f := func(kind string, v map[string]any, conf float64) mockFact {
		return mockFact{Kind: kind, Value: v, Page: page, Quote: line, Confidence: conf}
	}
	var out []mockFact
	dates := parseDates(line)
	switch {
	case (strings.Contains(l, "angebotsfrist") || strings.Contains(l, "schlusstermin") || strings.Contains(l, "eingang der angebote")) && len(dates) > 0:
		out = append(out, f("deadline_offer", map[string]any{"at": dates[0]}, 0.95))
	case (strings.Contains(l, "bieterfragen") || strings.Contains(l, "rückfragen") || strings.HasPrefix(l, "fragen ")) && len(dates) > 0:
		out = append(out, f("deadline_questions", map[string]any{"at": dates[0]}, 0.9))
	case strings.Contains(l, "bindefrist") && len(dates) > 0:
		out = append(out, f("deadline_binding", map[string]any{"at": dates[0]}, 0.9))
	case (strings.Contains(l, "ausführung") || strings.Contains(l, "vertragslaufzeit")) && len(dates) >= 2:
		out = append(out, f("execution_period", map[string]any{"from": dates[0], "to": dates[1]}, 0.85))
	}
	if strings.Contains(l, "einzureichen") || strings.Contains(l, "abzugeben") {
		mode := "unknown"
		switch {
		case strings.Contains(l, "elektronisch"):
			mode = "electronic"
		case strings.Contains(l, "schriftlich") || strings.Contains(l, "papier"):
			mode = "paper"
		}
		if mode != "unknown" {
			out = append(out, f("submission_form", map[string]any{"mode": mode}, 0.85))
		}
	}
	if strings.Contains(l, "zuschlagskriteri") || strings.Contains(l, "gewichtung") {
		for _, m := range reAward.FindAllStringSubmatch(line, -1) {
			name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(m[1]), "Zuschlagskriterien:"))
			if i := strings.LastIndex(name, ":"); i >= 0 {
				name = strings.TrimSpace(name[i+1:])
			}
			out = append(out, f("award_criterion", map[string]any{"name": name, "weightPercent": atoiDE(m[2])}, 0.8))
		}
	}
	if strings.Contains(l, "referenz") && !strings.Contains(l, "referenzliste") {
		if m := reCount.FindStringSubmatch(line); m != nil {
			v := map[string]any{"count": atoiDE(m[1])}
			if y := reYears.FindStringSubmatch(line); y != nil {
				v["years"] = atoiDE(y[1])
			}
			if c, ok := parseMoneyCents(line); ok {
				v["minValueCents"] = c
			}
			if strings.Contains(l, "brandschutz") || strings.Contains(l, "brandmelde") {
				v["trade"] = "Brandschutz"
			}
			v["mandatory"] = !optional(line)
			out = append(out, f("reference_requirement", v, 0.85))
		}
	}
	if strings.Contains(l, "nachweis") || strings.Contains(l, "zertifi") || strings.Contains(l, "eintragung") ||
		strings.Contains(l, "präqualifikation") || strings.Contains(l, "unbedenklichkeitsbescheinigung") {
		var types []string
		types = append(types, reDIN.FindAllString(line, -1)...)
		if strings.Contains(l, "handwerksrolle") {
			types = append(types, "Handwerksrolle")
		}
		if strings.Contains(l, "präqualifikation") || strings.Contains(l, "pq-vob") {
			types = append(types, "PQ-VOB")
		}
		if strings.Contains(l, "vds") {
			types = append(types, "VdS-Anerkennung")
		}
		if strings.Contains(l, "unbedenklichkeitsbescheinigung") {
			switch {
			case strings.Contains(l, "krankenkasse") || strings.Contains(l, "sozialversicherung"):
				types = append(types, "Unbedenklichkeitsbescheinigung Krankenkasse")
			case strings.Contains(l, "berufsgenossenschaft"):
				types = append(types, "Unbedenklichkeitsbescheinigung Berufsgenossenschaft")
			default:
				types = append(types, "Unbedenklichkeitsbescheinigung Finanzamt")
			}
		}
		for _, t := range types {
			out = append(out, f("certificate_requirement", map[string]any{"type": t, "mandatory": !optional(line)}, 0.85))
		}
	}
	if strings.Contains(l, "haftpflichtversicherung") {
		v := map[string]any{"kind": "Betriebshaftpflicht", "mandatory": !optional(line)}
		if c, ok := parseMoneyCents(line); ok {
			v["minCoverageCents"] = c
		}
		out = append(out, f("insurance_requirement", v, 0.85))
	}
	if strings.Contains(l, "umsatz") && strings.Contains(l, "mindest") {
		v := map[string]any{"mandatory": !optional(line)}
		if c, ok := parseMoneyCents(line); ok {
			v["minAnnualCents"] = c
		}
		if y := reYears.FindStringSubmatch(line); y != nil {
			v["years"] = atoiDE(y[1])
		}
		out = append(out, f("turnover_requirement", v, 0.8))
	}
	if strings.Contains(l, "eigenerklärung") && (strings.Contains(l, "formblatt") || strings.Contains(l, "vorzulegen") || strings.Contains(l, "beizufügen")) {
		v := map[string]any{"form": "eigenerklaerung", "mandatory": true}
		if m := reFormblatt.FindString(line); m != "" {
			v["name"] = m
		}
		out = append(out, f("required_form", v, 0.9))
	}
	if strings.Contains(l, "referenzliste") {
		v := map[string]any{"form": "referenzliste", "mandatory": true}
		if m := reFormblatt.FindString(line); m != "" {
			v["name"] = m
		}
		out = append(out, f("required_form", v, 0.9))
	}
	if strings.Contains(l, "vertragsstrafe") {
		v := map[string]any{}
		if ps := rePercent.FindAllStringSubmatch(line, -1); len(ps) > 0 {
			v["perDayPercent"] = strings.ReplaceAll(ps[0][1], ",", ".")
			if len(ps) > 1 {
				v["maxPercent"] = strings.ReplaceAll(ps[1][1], ",", ".")
			}
		}
		out = append(out, f("contract_penalty", v, 0.8))
	}
	if strings.Contains(l, "mängelansprüche") || strings.Contains(l, "gewährleistung") {
		if m := reWarranty.FindStringSubmatch(line); m != nil {
			out = append(out, f("warranty", map[string]any{"years": atoiDE(m[1])}, 0.8))
		}
	}
	if strings.HasPrefix(l, "ansprechpartner") || strings.HasPrefix(l, "kontakt:") {
		out = append(out, f("contact", map[string]any{"text": strings.TrimSpace(line[strings.Index(line, ":")+1:])}, 0.7))
	}
	return out
}
