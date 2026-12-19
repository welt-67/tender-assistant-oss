package httpapi

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/signals"
	"github.com/welt-67/tender-assistant/internal/vault"
)

func record(r *http.Request, tx pgx.Tx, action, target string, sig signals.Signal) error {
	p := principal(r)
	if err := vault.Audit(r.Context(), tx, p.TenantID, p.Subject, action, target); err != nil {
		return err
	}
	return emit(r, tx, action, target, sig)
}

func emit(r *http.Request, tx pgx.Tx, kind, subject string, sig signals.Signal) error {
	sig.Actor = signals.User(principal(r).Subject)
	if sig.Kind == "" {
		sig.Kind = kind
	}
	if sig.Subject == "" {
		sig.Subject = subject
	}
	_, err := signals.Emit(r.Context(), tx, sig)
	return err
}

func (s *Server) ListTenderSignals(w http.ResponseWriter, r *http.Request, id api.TenderId, params api.ListTenderSignalsParams) {
	var after int64
	if params.After != nil {
		after = *params.After
	}
	out := []api.Signal{}
	err := s.tenant(r, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT exists(SELECT 1 FROM tenders WHERE id = $1)`, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errNotFound
		}
		rows, err := tx.Query(r.Context(), `SELECT s.id, s.at, s.actor, s.kind, s.state, s.tender_id, s.document_id, s.subject, s.run_id,
				s.supersedes, EXISTS (SELECT 1 FROM signals x WHERE x.supersedes = s.id), s.message, s.data
			FROM signals s WHERE s.tender_id = $1 AND s.id > $2 ORDER BY s.id LIMIT 500`, id, after)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (api.Signal, error) {
			var sg api.Signal
			var resolved bool
			err := row.Scan(&sg.Id, &sg.At, &sg.Actor, &sg.Kind, &sg.State, &sg.TenderId, &sg.DocumentId, &sg.Subject, &sg.RunId,
				&sg.Supersedes, &resolved, &sg.Message, &sg.Data)
			sg.Resolved = &resolved
			return sg, err
		})
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
