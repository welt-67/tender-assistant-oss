package llm

import (
	"context"
	"strings"
)

type MockDecider struct{}

const MockDecisionModel = "mock-decider-1"

func (MockDecider) Name() string { return "mock-decider" }

func (MockDecider) Decide(_ context.Context, req DecideRequest) (DecideResponse, error) {
	in := words(req.Input)
	resp := DecideResponse{Model: MockDecisionModel, TokensIn: EstimateTokens(req.Input)}
	for _, q := range req.Questions {
		a := Answer{Name: q.Name, Type: q.Type}
		switch q.Type {
		case Predicate:
			a.Probability = 0.5
		case Choice:
			best, bestHits := "", 0
			for _, c := range q.Choices {
				hits := 0
				for w := range words(c.Value + " " + c.Description) {
					if in[w] {
						hits++
					}
				}
				if hits > bestHits {
					best, bestHits = c.Value, hits
				}
			}
			if best == "" {
				best = q.Choices[0].Value
				for _, c := range q.Choices {
					if c.Value == DecisionOther {
						best = c.Value
					}
				}
			}
			a.Choice, a.Confidence = best, 0.5
			a.Probabilities = map[string]float64{best: 0.5}
		case Score:
			mid := (len(q.Levels) - 1) / 2
			a.Score, a.Confidence = float64(mid), 0.5
			a.Probabilities = map[string]float64{q.Levels[mid].Label: 0.5}
		}
		resp.Answers = append(resp.Answers, a)
	}
	return resp, nil
}

func words(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == 'ä' || r == 'ö' || r == 'ü' || r == 'ß')
	}) {
		if len(w) >= 4 {
			m[w] = true
		}
	}
	return m
}
