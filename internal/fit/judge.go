package fit

import (
	"github.com/google/uuid"

	"github.com/welt-67/tender-assistant/internal/api"
)

type Verdict string

const (
	Fits       Verdict = "fits"
	DoesNotFit Verdict = "does_not_fit"
	Review     Verdict = "needs_review"
)

type By string

const (
	ByRule          By = "rule"
	ByDecisionModel By = "decision_model"
)

const (
	FitAbove    = 0.8
	RejectBelow = 0.2
)

var DecisionsCalibrated = false

type Pair struct {
	Requirement, Evidence uuid.UUID
}

type Decision struct {
	Probability float64
	Refused     bool
	Model       string
}

type Decisions map[Pair]Decision

type Outcome struct {
	Verdict Verdict
	By      By
	Reason  api.Message
}

func msg(key string, params map[string]any) api.Message {
	if len(params) == 0 {
		return api.Message{Key: key}
	}
	return api.Message{Key: key, Params: &params}
}

func ScopeRule(requirementText, evidenceText string) Outcome {
	want := Scopes(requirementText)
	if len(want) == 0 {
		return Outcome{Fits, ByRule, msg("fit.matches", nil)}
	}
	have := Scopes(evidenceText)
	switch {
	case len(have) == 0:
		return Outcome{Review, ByRule, msg("fit.scope_unknown", map[string]any{"want": Join(want)})}
	case overlap(have, want):
		return Outcome{Fits, ByRule, msg("fit.scope_match", map[string]any{"have": Join(have), "want": Join(want)})}
	}
	return Outcome{DoesNotFit, ByRule, msg("fit.scope_mismatch", map[string]any{"have": Join(have), "want": Join(want)})}
}

func Judge(p Pair, requirementText, evidenceText string, d Decisions) Outcome {
	o := ScopeRule(requirementText, evidenceText)
	if o.Verdict != Review {
		return o
	}
	dec, ok := d[p]
	if !ok || dec.Refused {
		return o
	}
	pct := map[string]any{"percent": int(dec.Probability*100 + 0.5)}
	switch {
	case dec.Probability >= FitAbove && DecisionsCalibrated:
		return Outcome{Fits, ByDecisionModel, msg("fit.decision_fits", pct)}
	case dec.Probability <= RejectBelow && DecisionsCalibrated:
		return Outcome{DoesNotFit, ByDecisionModel, msg("fit.decision_rejects", pct)}
	case dec.Probability >= FitAbove:
		return Outcome{Review, ByDecisionModel, msg("fit.decision_likely_fits", pct)}
	case dec.Probability <= RejectBelow:
		return Outcome{Review, ByDecisionModel, msg("fit.decision_likely_rejects", pct)}
	}
	return Outcome{Review, ByDecisionModel, msg("fit.decision_unsure", pct)}
}
