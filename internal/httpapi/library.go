package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/auth"
	"github.com/welt-67/tender-assistant/internal/extract"
	"github.com/welt-67/tender-assistant/internal/library"
	"github.com/welt-67/tender-assistant/internal/pipeline"
	"github.com/welt-67/tender-assistant/internal/scan"
	"github.com/welt-67/tender-assistant/internal/signals"
	"github.com/welt-67/tender-assistant/internal/similar"
	"github.com/welt-67/tender-assistant/internal/vault"
)

func (s *Server) ListDocuments(w http.ResponseWriter, r *http.Request) {
	var out []api.LibraryDocument
	err := s.tenant(r, func(tx pgx.Tx) (err error) {
		out, err = library.List(r.Context(), tx, nil)
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) UploadLibraryDocuments(w http.ResponseWriter, r *http.Request) {
	files, ok := readUploads(w, r)
	if !ok {
		return
	}
	p := principal(r)
	out := []api.LibraryDocument{}
	budgetLeft := true
	err := s.tenant(r, func(tx pgx.Tx) (err error) {
		if budgetLeft, err = hasBudget(r.Context(), tx, p.TenantID); err != nil || !budgetLeft {
			return err
		}
		for _, f := range files {
			ins, err := library.Insert(r.Context(), tx, s.Files, p.TenantID, f.name, f.data, nil)
			if err != nil {
				return err
			}
			id, sum, duplicate := ins.ID, ins.SHA256, ins.Duplicate
			if !duplicate {
				if err := pipeline.EnqueueDocument(r.Context(), tx, p.TenantID, id); err != nil {
					return err
				}
			}
			if err := record(r, tx, "library.upload", id.String(), signals.Signal{Kind: "doc.uploaded",
				DocumentID: &id, Subject: "document:" + id.String(), Data: map[string]any{"filename": f.name, "bytes": len(f.data),
					"sha256": sum, "scope": "library", "duplicate": duplicate}}); err != nil {
				return err
			}
			docs, err := library.List(r.Context(), tx, &id)
			if err != nil {
				return err
			}
			out = append(out, docs...)
		}
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	if !budgetLeft {
		writeErr(w, http.StatusPaymentRequired, "error.budget_exceeded", nil)
		return
	}
	writeJSON(w, http.StatusAccepted, out)
}

func (s *Server) DeleteDocument(w http.ResponseWriter, r *http.Request, id api.DocumentId) {
	p := principal(r)
	err := s.tenant(r, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `DELETE FROM documents WHERE id = $1 AND tender_id IS NULL`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errNotFound
		}
		return record(r, tx, "library.delete", id.String(), signals.Signal{Kind: "doc.deleted", DocumentID: &id,
			Subject: "document:" + id.String()})
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := scan.Tenant(r.Context(), s.Store, p.TenantID); err != nil {
		slog.Error("rescan after delete failed", "error", err)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) GetLibraryDocumentPage(w http.ResponseWriter, r *http.Request, docID api.DocumentId, page int) {
	var out api.DocumentPage
	err := s.tenant(r, func(tx pgx.Tx) error {
		var pages []extract.Page
		if err := tx.QueryRow(r.Context(), `SELECT filename, pages FROM documents WHERE id = $1`, docID).Scan(&out.Filename, &pages); err != nil {
			return err
		}
		for _, p := range pages {
			if p.Number == page {
				out.DocumentId, out.Page, out.Pages, out.Text = docID, page, len(pages), p.Text
				return nil
			}
		}
		return errNotFound
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) AdoptDocumentFact(w http.ResponseWriter, r *http.Request, factID openapi_types.UUID) {
	p := principal(r)
	var res api.AdoptResult
	err := s.tenant(r, func(tx pgx.Tx) (err error) {
		if res, err = library.Adopt(r.Context(), tx, p.TenantID, factID); err != nil {
			return err
		}
		return record(r, tx, "library.adopt", factID.String(), signals.Signal{Kind: "library.adopted",
			Subject: "document_fact:" + factID.String(), Data: map[string]any{"kind": string(res.Kind), "id": res.Id.String()}})
	})
	if errors.Is(err, library.ErrNotAdoptable) {
		writeErr(w, http.StatusConflict, "error.not_adoptable", nil)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

var tenderStatuses = map[api.TenderStatus]bool{"preparing": true, "submitted": true, "won": true, "lost": true, "dropped": true}

func (s *Server) SetTenderStatus(w http.ResponseWriter, r *http.Request, id api.TenderId) {
	var in api.TenderStatusInput
	if err := decode(r, &in); err != nil || !tenderStatuses[in.Status] {
		writeErr(w, http.StatusBadRequest, "error.bad_request", nil)
		return
	}
	t, err := s.setTenderStatus(r.Context(), principal(r), id, in.Status)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) setTenderStatus(ctx context.Context, p auth.Principal, id uuid.UUID, status api.TenderStatus) (api.Tender, error) {
	var t api.Tender
	err := s.Store.Tenant(ctx, p.TenantID, func(tx pgx.Tx) error {
		var from string
		if err := tx.QueryRow(ctx, `SELECT status FROM tenders WHERE id = $1`, id).Scan(&from); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE tenders SET status = $2, submitted_at = CASE
				WHEN $2 IN ('submitted', 'won', 'lost') THEN coalesce(submitted_at, now()) ELSE NULL END WHERE id = $1`, id, string(status))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errNotFound
		}
		if err := vault.Audit(ctx, tx, p.TenantID, p.Subject, "tender.status."+string(status), id.String()); err != nil {
			return err
		}
		if _, err := signals.Emit(ctx, tx, signals.Signal{Actor: signals.User(p.Subject), Kind: "tender.status", TenderID: &id,
			Subject: "tender:" + id.String(), Data: map[string]any{"from": from, "to": string(status)}}); err != nil {
			return err
		}
		t, err = s.loadTender(ctx, tx, id)
		return err
	})
	if err != nil {
		return t, err
	}
	if err := scan.Tenant(ctx, s.Store, p.TenantID); err != nil {
		slog.ErrorContext(ctx, "rescan after status change failed", "error", err)
	}
	return t, nil
}

func (s *Server) ListSimilarBids(w http.ResponseWriter, r *http.Request, id api.TenderId) {
	var out []api.SimilarBid
	err := s.tenant(r, func(tx pgx.Tx) error {
		var noticeID uuid.UUID
		if err := tx.QueryRow(r.Context(), `SELECT notice_id FROM tenders WHERE id = $1`, id).Scan(&noticeID); err != nil {
			return err
		}
		n, err := similar.NoticeItem(r.Context(), tx, noticeID)
		if err != nil {
			return err
		}
		past, err := similar.PastBids(r.Context(), tx)
		if err != nil {
			return err
		}
		out = similar.Rank(n, past)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
