package fit

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func LoadDecisions(ctx context.Context, tx pgx.Tx, tenderID uuid.UUID) (Decisions, error) {
	rows, err := tx.Query(ctx, `SELECT requirement_id, evidence_id, probability, refused, model FROM fit_decisions WHERE tender_id = $1`, tenderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := Decisions{}
	for rows.Next() {
		var p Pair
		var d Decision
		if err := rows.Scan(&p.Requirement, &p.Evidence, &d.Probability, &d.Refused, &d.Model); err != nil {
			return nil, err
		}
		out[p] = d
	}
	return out, rows.Err()
}

func SaveDecision(ctx context.Context, tx pgx.Tx, tenantID, tenderID uuid.UUID, p Pair, d Decision, questionVersion string) error {
	_, err := tx.Exec(ctx, `INSERT INTO fit_decisions (tenant_id, tender_id, requirement_id, evidence_id, probability, refused, model,
		question_version) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (requirement_id, evidence_id) DO UPDATE
		SET probability = excluded.probability, refused = excluded.refused, model = excluded.model,
		question_version = excluded.question_version, created_at = now()`,
		tenantID, tenderID, p.Requirement, p.Evidence, d.Probability, d.Refused, d.Model, questionVersion)
	return err
}
