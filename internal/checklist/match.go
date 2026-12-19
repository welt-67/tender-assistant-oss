package checklist

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/fit"
	"github.com/welt-67/tender-assistant/internal/llm"
	"github.com/welt-67/tender-assistant/internal/signals"
)

const FitQuestionVersion = "evidence_fit.v1"

const maxEvidenceChars = 2500

type openPair struct {
	pair          fit.Pair
	requirement   string
	evidenceLabel string
	evidenceText  string
}

func openPairs(reqs []Requirement, v Vault, items []api.ChecklistItem) []openPair {
	byID := map[uuid.UUID]Requirement{}
	for _, r := range reqs {
		byID[r.ID] = r
	}
	var out []openPair
	for _, it := range items {
		if it.Candidates == nil {
			continue
		}
		r := byID[it.RequirementId]
		for _, c := range *it.Candidates {
			if c.Verdict != "needs_review" || c.DecidedBy != "rule" || c.Reason.Key != "fit.scope_unknown" {
				continue
			}
			id, err := uuid.Parse(c.Evidence.Id)
			if err != nil {
				continue
			}
			p := fit.Pair{Requirement: r.ID, Evidence: id}
			if _, done := v.Decisions[p]; done {
				continue
			}
			text := v.text(id, c.Evidence.Label)
			if len(text) > maxEvidenceChars {
				text = text[:maxEvidenceChars]
			}
			out = append(out, openPair{pair: p, requirement: r.text(), evidenceLabel: c.Evidence.Label, evidenceText: text})
		}
	}
	return out
}

func fitRequest(pairs []openPair) llm.DecideRequest {
	var b strings.Builder
	b.WriteString("Abgleich von Eignungsanforderungen aus einer Ausschreibung mit Nachweisen einer Firma. " +
		"Gültigkeit, Fristen und Mindestwerte sind bereits geprüft; bewerte nur, ob der Nachweis inhaltlich die geforderte " +
		"Leistung oder den geforderten Geltungsbereich abdeckt.\n")
	req := llm.DecideRequest{Task: "evidence_fit", QuestionVersion: FitQuestionVersion}
	for i, p := range pairs {
		fmt.Fprintf(&b, "\n### Paar %d\nAnforderung: %s\nNachweis: %s\n%s\n", i+1, p.requirement, p.evidenceLabel, p.evidenceText)
		req.Questions = append(req.Questions, llm.Question{Type: llm.Predicate, Name: fmt.Sprintf("pair_%d", i+1),
			Instructions: fmt.Sprintf("Paar %d: Deckt der Nachweis die Anforderung inhaltlich ab (gleiche Leistung, gleiches Gewerk, gleicher Geltungsbereich)?", i+1)})
	}
	req.Input = b.String()
	return req
}

func Match(ctx context.Context, gw *llm.Gateway, tx pgx.Tx, tenantID, tenderID uuid.UUID) (int, error) {
	if gw == nil || !gw.CanDecide() {
		return 0, nil
	}
	in, err := load(ctx, tx, tenderID)
	if err != nil {
		return 0, err
	}
	cl := Evaluate(in.reqs, in.vault, in.deadline, in.now)
	pairs := openPairs(in.reqs, in.vault, cl.Items)
	if len(pairs) == 0 {
		return 0, nil
	}
	if len(pairs) > llm.MaxQuestions {
		pairs = pairs[:llm.MaxQuestions]
	}
	resp, err := gw.Decide(ctx, tx, tenantID, &tenderID, fitRequest(pairs))
	if err != nil {
		return 0, err
	}
	for i, p := range pairs {
		a, ok := resp.Get(fmt.Sprintf("pair_%d", i+1))
		if !ok {
			continue
		}
		d := fit.Decision{Probability: a.Probability, Refused: a.Refused, Model: resp.Model}
		if err := fit.SaveDecision(ctx, tx, tenantID, tenderID, p.pair, d, FitQuestionVersion); err != nil {
			return 0, err
		}
		sig := signals.Signal{Actor: signals.ActorArchivist, Kind: "library.match", State: signals.Done, TenderID: &tenderID,
			Subject: "requirement:" + p.pair.Requirement.String(), Data: map[string]any{"requirement_id": p.pair.Requirement.String(),
				"evidence_id": p.pair.Evidence.String(), "probability": a.Probability, "refused": a.Refused,
				"question_version": FitQuestionVersion}}
		if src := in.vault.Library.Source(p.pair.Evidence); src != nil {
			docID := src.DocumentId
			sig.DocumentID = &docID
			sig.Data["document_id"] = docID.String()
		}
		if _, err := signals.Emit(ctx, tx, sig); err != nil {
			return 0, err
		}
	}
	return len(pairs), nil
}
