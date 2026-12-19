package extract

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/welt-67/tender-assistant/internal/llm"
)

const PromptVersion = "extract_facts.v1"

const ReviewThreshold = 0.75

var Kinds = map[string]bool{
	"deadline_offer": true, "deadline_questions": true, "deadline_binding": true, "execution_period": true,
	"submission_form": true, "award_criterion": true, "reference_requirement": true, "certificate_requirement": true,
	"insurance_requirement": true, "turnover_requirement": true, "required_form": true, "contract_penalty": true,
	"warranty": true, "contact": true,
}

const systemPrompt = `Du extrahierst Fakten aus deutschen Vergabeunterlagen (Bau, NRW). Antworte nur mit JSON:
{"facts":[{"kind":"<kind>","value":{...},"page":<Seitennummer>,"quote":"<wörtliches Zitat aus der Seite>","confidence":<0..1>}]}
Erlaubte kinds und value-Felder:
- deadline_offer, deadline_questions, deadline_binding: {"at": RFC3339 mit Zeitzone Europe/Berlin}
- execution_period: {"from": RFC3339, "to": RFC3339}
- submission_form: {"mode": "electronic"|"paper"}
- award_criterion: {"name": string, "weightPercent": number}
- reference_requirement: {"count": int, "years": int, "minValueCents": int, "trade": string, "mandatory": bool}
- certificate_requirement: {"type": string (z.B. "DIN 14675", "Handwerksrolle", "PQ-VOB"), "mandatory": bool}
- insurance_requirement: {"kind": "Betriebshaftpflicht", "minCoverageCents": int, "mandatory": bool}
- turnover_requirement: {"minAnnualCents": int, "years": int, "mandatory": bool}
- required_form: {"form": "eigenerklaerung"|"referenzliste"|"other", "name": string, "mandatory": bool}
- contract_penalty: {"perDayPercent": string, "maxPercent": string}
- warranty: {"years": int}
- contact: {"text": string}
Regeln: Das Zitat muss wörtlich auf der angegebenen Seite stehen. Erfinde nichts. Keine rechtliche Bewertung.
Wenn unsicher, setze confidence niedrig.`

type Page struct {
	Number int    `json:"page"`
	Text   string `json:"text"`
}

type Fact struct {
	Kind        string         `json:"kind"`
	Value       map[string]any `json:"value"`
	Page        int            `json:"page"`
	Quote       string         `json:"quote"`
	Confidence  float64        `json:"confidence"`
	NeedsReview bool           `json:"-"`
}

type Result struct {
	Facts []Fact
	Model string
}

func BuildInput(filename string, pages []Page) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Dokument: %s\n", filename)
	for _, p := range pages {
		fmt.Fprintf(&b, "<<<SEITE %d>>>\n%s\n", p.Number, p.Text)
	}
	return b.String()
}

func Document(ctx context.Context, gw *llm.Gateway, tx pgx.Tx, tenantID, tenderID uuid.UUID, filename string, pages []Page) (Result, error) {
	resp, err := gw.Call(ctx, tx, tenantID, &tenderID, llm.Request{
		Task: "extract_facts", PromptVersion: PromptVersion, System: systemPrompt,
		Input: BuildInput(filename, pages), JSON: true,
	})
	if err != nil {
		return Result{}, err
	}
	facts, err := Validate(resp.Output, pages)
	if err != nil {
		return Result{}, err
	}
	return Result{Facts: facts, Model: resp.Model}, nil
}

var spaces = regexp.MustCompile(`\s+`)

func norm(s string) string {
	return strings.ToLower(strings.TrimSpace(spaces.ReplaceAllString(s, " ")))
}

func Validate(output string, pages []Page) ([]Fact, error) {
	return ValidateKinds(output, pages, Kinds)
}

func ValidateKinds(output string, pages []Page, kinds map[string]bool) ([]Fact, error) {
	var parsed struct {
		Facts []Fact `json:"facts"`
	}
	if err := json.Unmarshal([]byte(output), &parsed); err != nil {
		return nil, fmt.Errorf("extract: model output is not valid JSON: %w", err)
	}
	byNum := map[int]string{}
	for _, p := range pages {
		byNum[p.Number] = norm(p.Text)
	}
	out := make([]Fact, 0, len(parsed.Facts))
	for _, f := range parsed.Facts {
		if !kinds[f.Kind] || f.Quote == "" {
			continue
		}
		if f.Value == nil {
			f.Value = map[string]any{}
		}
		if f.Confidence <= 0 || f.Confidence > 1 {
			f.Confidence = 0.5
		}
		text, ok := byNum[f.Page]
		if !ok || !strings.Contains(text, norm(f.Quote)) {

			f.Confidence = f.Confidence * 0.5
		}
		f.NeedsReview = f.Confidence < ReviewThreshold
		out = append(out, f)
	}
	return out, nil
}

type Requirement struct {
	Type      string
	Params    map[string]any
	Mandatory bool
}

func RequirementFor(f Fact) (Requirement, bool) {
	mandatory := true
	if m, ok := f.Value["mandatory"].(bool); ok {
		mandatory = m
	}
	switch f.Kind {
	case "reference_requirement":
		return Requirement{"reference", f.Value, mandatory}, true
	case "certificate_requirement":
		return Requirement{"certificate", f.Value, mandatory}, true
	case "insurance_requirement":
		return Requirement{"insurance", f.Value, mandatory}, true
	case "turnover_requirement":
		return Requirement{"turnover", f.Value, mandatory}, true
	case "required_form":
		return Requirement{"form", f.Value, mandatory}, true
	}
	return Requirement{}, false
}
