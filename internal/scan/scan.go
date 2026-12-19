package scan

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/checklist"
	"github.com/welt-67/tender-assistant/internal/db"
	"github.com/welt-67/tender-assistant/internal/library"
	"github.com/welt-67/tender-assistant/internal/signals"
	"github.com/welt-67/tender-assistant/internal/similar"
	"github.com/welt-67/tender-assistant/internal/vault"
)

var reDIN = regexp.MustCompile(`DIN(?: EN)? \d{3,5}(?:-\d+)?`)

func RequiredProofs(text string) []string {
	l := strings.ToLower(text)
	var out []string
	seen := map[string]bool{}
	add := func(t string) {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	for _, m := range reDIN.FindAllString(text, -1) {
		add(m)
	}
	if strings.Contains(l, "vds") {
		add("VdS-Anerkennung")
	}
	if strings.Contains(l, "handwerksrolle") {
		add("Handwerksrolle")
	}
	if strings.Contains(l, "präqualifi") || strings.Contains(l, "pq-vob") {
		add("PQ-VOB")
	}
	return out
}

type Proofs struct {
	Certificates []api.Certificate
	Library      library.Evidence
}

func (p Proofs) all() []api.Certificate {
	return append(append([]api.Certificate{}, p.Certificates...), p.Library.Certificates...)
}

func Hints(types []string, p Proofs, now time.Time) []api.EvidenceHint {
	out := []api.EvidenceHint{}
	for _, want := range types {
		h := api.EvidenceHint{Label: api.Message{Key: "req.certificate", Params: &map[string]any{"type": want}}, Status: "missing"}
		var best *api.Certificate
		for _, c := range p.all() {
			if !checklist.Matches(c.Type, want) {
				continue
			}
			if best == nil || best.ValidTo != nil && (c.ValidTo == nil || c.ValidTo.Time.After(best.ValidTo.Time)) {
				cc := c
				best = &cc
			}
		}
		if best != nil {
			ev := api.Evidence{Kind: "certificate", Id: best.Id.String(), Label: best.Type}
			if src := p.Library.Source(best.Id); src != nil {
				ev.Kind, ev.Source, ev.Label = "document", src, best.Type+" ("+src.Filename+")"
			}
			h.Evidence = &ev
			h.Status = "available"
			if best.ValidTo != nil && best.ValidTo.Time.Before(now) {
				h.Status = "expired"
			}
		}
		out = append(out, h)
	}
	return out
}

func Alerts(ctx context.Context, tx pgx.Tx, noticeIDs []uuid.UUID, now time.Time) (int, error) {
	ctx, span := otel.Tracer("tender-assistant/scan").Start(ctx, "scan.alerts")
	defer span.End()
	past, err := similar.PastBids(ctx, tx)
	if err != nil {
		return 0, err
	}
	var p Proofs
	if p.Certificates, err = vault.ListCertificates(ctx, tx); err != nil {
		return 0, err
	}
	if p.Library, err = library.LoadEvidence(ctx, tx, now); err != nil {
		return 0, err
	}
	q := `SELECT a.id, a.notice_id FROM alerts a JOIN notices n ON n.id = a.notice_id
		WHERE (n.deadline_at IS NULL OR n.deadline_at > $1::timestamptz - interval '1 day')`
	args := []any{now}
	if noticeIDs != nil {
		q += ` AND a.notice_id = ANY($2)`
		args = append(args, noticeIDs)
	}
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	type pair struct{ alert, notice uuid.UUID }
	pairs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (pair, error) {
		var x pair
		return x, r.Scan(&x.alert, &x.notice)
	})
	if err != nil {
		return 0, err
	}
	withSimilar, hints, best := 0, 0, 0.0
	for _, x := range pairs {
		n, err := similar.NoticeItem(ctx, tx, x.notice)
		if err != nil {
			return 0, err
		}
		res := api.AlertScan{Similar: similar.Rank(n, past), Evidence: Hints(RequiredProofs(n.Text), p, now)}
		if len(res.Similar) > 0 {
			withSimilar++
			if float64(res.Similar[0].Score) > best {
				best = float64(res.Similar[0].Score)
			}
		}
		hints += len(res.Evidence)
		raw, _ := json.Marshal(res)
		if _, err := tx.Exec(ctx, `UPDATE alerts SET scan = $2 WHERE id = $1`, x.alert, raw); err != nil {
			return 0, err
		}
	}
	span.SetAttributes(attribute.Int("scan.alerts", len(pairs)), attribute.Int("scan.with_similar", withSimilar))
	if len(pairs) > 0 {
		if _, err := signals.Emit(ctx, tx, signals.Signal{Actor: signals.ActorArchivist, Kind: "similar.found", Subject: "scan",
			Data: map[string]any{"alerts": len(pairs), "with_similar": withSimilar, "best_score": best, "evidence_hints": hints,
				"past_bids": len(past)}}); err != nil {
			return 0, err
		}
	}
	return len(pairs), nil
}

func Tenant(ctx context.Context, store *db.Store, tenantID uuid.UUID) error {
	return store.Tenant(ctx, tenantID, func(tx pgx.Tx) error {
		_, err := Alerts(ctx, tx, nil, time.Now())
		return err
	})
}

func Notices(ctx context.Context, store *db.Store, noticeIDs []uuid.UUID) error {
	if len(noticeIDs) == 0 {
		return nil
	}
	var tenants []uuid.UUID
	err := store.System(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT tenant_id FROM alerts WHERE notice_id = ANY($1)`, noticeIDs)
		if err != nil {
			return err
		}
		tenants, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	if err != nil {
		return err
	}
	for _, t := range tenants {
		if err := store.Tenant(ctx, t, func(tx pgx.Tx) error {
			_, err := Alerts(ctx, tx, noticeIDs, time.Now())
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}
