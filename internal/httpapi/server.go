package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/welt-67/tender-assistant/internal/alerts"
	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/auth"
	"github.com/welt-67/tender-assistant/internal/checklist"
	"github.com/welt-67/tender-assistant/internal/db"
	"github.com/welt-67/tender-assistant/internal/extract"
	"github.com/welt-67/tender-assistant/internal/forms"
	"github.com/welt-67/tender-assistant/internal/ingest"
	"github.com/welt-67/tender-assistant/internal/library"
	"github.com/welt-67/tender-assistant/internal/llm"
	"github.com/welt-67/tender-assistant/internal/parser"
	"github.com/welt-67/tender-assistant/internal/pipeline"
	"github.com/welt-67/tender-assistant/internal/scan"
	"github.com/welt-67/tender-assistant/internal/signals"
	"github.com/welt-67/tender-assistant/internal/sources"
	"github.com/welt-67/tender-assistant/internal/storage"
	"github.com/welt-67/tender-assistant/internal/vault"
)

const maxUpload = 200 << 20

type Server struct {
	Store        *db.Store
	Auth         auth.Authenticator
	Files        storage.FS
	Adapters     []ingest.Adapter
	Mailer       alerts.Mailer
	AppURL       string
	AdminEnabled bool
	Gateway      *llm.Gateway
	Sources      *sources.Service
}

var _ api.ServerInterface = (*Server)(nil)

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	return api.HandlerWithOptions(s, api.StdHTTPServerOptions{
		BaseURL:     "/api",
		BaseRouter:  mux,
		Middlewares: []api.MiddlewareFunc{s.authenticate},
		ErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeErr(w, http.StatusBadRequest, "error.bad_request", map[string]any{"detail": err.Error()})
		},
	})
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Pattern != "" {
			route := strings.TrimPrefix(r.Pattern, r.Method+" ")
			span := trace.SpanFromContext(r.Context())
			span.SetName(r.Method + " " + route)
			span.SetAttributes(semconv.HTTPRoute(route))
			if l, ok := otelhttp.LabelerFromContext(r.Context()); ok {
				l.Add(semconv.HTTPRoute(route))
			}
		}
		if r.URL.Path == "/api/health" {
			next.ServeHTTP(w, r)
			return
		}
		p, err := s.Auth.Authenticate(r)
		if err != nil {
			slog.Debug("auth failed", "error", err)
			writeErr(w, http.StatusUnauthorized, "error.unauthenticated", nil)
			return
		}
		trace.SpanFromContext(r.Context()).SetAttributes(attribute.String("tenant.id", p.TenantID.String()))
		next.ServeHTTP(w, r.WithContext(auth.With(r.Context(), p)))
	})
}

func principal(r *http.Request) auth.Principal {
	p, _ := auth.From(r.Context())
	return p
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code string, params map[string]any) {
	e := api.Error{Code: code}
	if params != nil {
		e.Params = &params
	}
	writeJSON(w, status, e)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, errNotFound) {
		writeErr(w, http.StatusNotFound, "error.not_found", nil)
		return
	}
	slog.Error("api error", "error", err)
	writeErr(w, http.StatusInternalServerError, "error.internal", nil)
}

var errNotFound = errors.New("not found")

func (s *Server) tenant(r *http.Request, fn func(pgx.Tx) error) error {
	return s.Store.Tenant(r.Context(), principal(r).TenantID, fn)
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	return dec.Decode(v)
}

func (s *Server) GetHealth(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.Pool.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, api.Health{Status: "Unhealthy"})
		return
	}
	writeJSON(w, http.StatusOK, api.Health{Status: "Healthy"})
}

func (s *Server) GetMe(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	writeJSON(w, http.StatusOK, api.Me{TenantId: p.TenantID, TenantName: p.TenantName, Email: p.Email, Locale: "de-DE"})
}

func (s *Server) GetProfile(w http.ResponseWriter, r *http.Request) {
	var p api.Profile
	err := s.tenant(r, func(tx pgx.Tx) error {
		err := tx.QueryRow(r.Context(), `SELECT cpv_prefixes, nuts_prefixes, keywords, value_min, value_max, digest_email FROM profiles`).
			Scan(&p.CpvPrefixes, &p.NutsPrefixes, &p.Keywords, &p.ValueMinCents, &p.ValueMaxCents, &p.DigestEmail)
		if errors.Is(err, pgx.ErrNoRows) {
			p = api.Profile{CpvPrefixes: []string{}, NutsPrefixes: []string{}, Keywords: []string{}}
			return nil
		}
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func clean(in []string) []string {
	out := []string{}
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (s *Server) PutProfile(w http.ResponseWriter, r *http.Request) {
	var p api.Profile
	if err := decode(r, &p); err != nil {
		writeErr(w, http.StatusBadRequest, "error.bad_request", nil)
		return
	}
	p.CpvPrefixes, p.NutsPrefixes, p.Keywords = clean(p.CpvPrefixes), clean(p.NutsPrefixes), clean(p.Keywords)
	tid := principal(r).TenantID
	err := s.tenant(r, func(tx pgx.Tx) error {
		_, err := tx.Exec(r.Context(), `INSERT INTO profiles (tenant_id, cpv_prefixes, nuts_prefixes, keywords, value_min, value_max, digest_email)
			VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (tenant_id) DO UPDATE SET cpv_prefixes = excluded.cpv_prefixes,
			nuts_prefixes = excluded.nuts_prefixes, keywords = excluded.keywords, value_min = excluded.value_min,
			value_max = excluded.value_max, digest_email = excluded.digest_email`,
			tid, p.CpvPrefixes, p.NutsPrefixes, p.Keywords, p.ValueMinCents, p.ValueMaxCents, p.DigestEmail)
		if err != nil {
			return err
		}

		_, err = tx.Exec(r.Context(), `DELETE FROM alerts WHERE feedback IS NULL AND notice_id NOT IN (SELECT notice_id FROM tenders)`)
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	if _, err := alerts.Rematch(r.Context(), s.Store); err != nil {
		slog.Error("rematch failed", "error", err)
	}
	if err := scan.Tenant(r.Context(), s.Store, tid); err != nil {
		slog.Error("rescan failed", "error", err)
	}
	writeJSON(w, http.StatusOK, p)
}

const noticeCols = `n.id, n.source, n.source_id, n.title, n.description, n.buyer, n.place, n.cpv, n.nuts, n.procedure,
	n.value_cents, n.deadline_at, n.published_at, n.portal_url`

func scanNotice(row interface{ Scan(...any) error }, n *api.Notice, extra ...any) error {
	var desc, place string
	dest := append([]any{&n.Id, &n.Source, &n.SourceId, &n.Title, &desc, &n.Buyer, &place, &n.Cpv, &n.Nuts, &n.Procedure,
		&n.ValueCents, &n.DeadlineAt, &n.PublishedAt, &n.PortalUrl}, extra...)
	if err := row.Scan(dest...); err != nil {
		return err
	}
	n.Description, n.Place = &desc, &place
	return nil
}

func (s *Server) GetNotice(w http.ResponseWriter, r *http.Request, id api.NoticeId) {
	var n api.Notice
	err := s.tenant(r, func(tx pgx.Tx) error {
		return scanNotice(tx.QueryRow(r.Context(), `SELECT `+noticeCols+` FROM notices n WHERE n.id = $1`, id), &n)
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (s *Server) ListAlerts(w http.ResponseWriter, r *http.Request) {
	out := []api.Alert{}
	err := s.tenant(r, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT `+noticeCols+`, a.id, a.score, a.fit, a.reasons, a.feedback, a.created_at, t.id, a.scan
			FROM alerts a JOIN notices n ON n.id = a.notice_id LEFT JOIN tenders t ON t.notice_id = a.notice_id
			WHERE n.deadline_at IS NULL OR n.deadline_at > now() - interval '1 day'
			ORDER BY (a.feedback = 'irrelevant') NULLS FIRST, a.score DESC, n.deadline_at`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a api.Alert
			var reasons, scanRaw []byte
			var fb *string
			if err := scanNotice(rows, &a.Notice, &a.Id, &a.Score, &a.Fit, &reasons, &fb, &a.CreatedAt, &a.TenderId, &scanRaw); err != nil {
				return err
			}
			a.Scan = api.AlertScan{Similar: []api.SimilarBid{}, Evidence: []api.EvidenceHint{}}
			if err := json.Unmarshal(scanRaw, &a.Scan); err != nil {
				return err
			}
			if a.Scan.Similar == nil {
				a.Scan.Similar = []api.SimilarBid{}
			}
			if a.Scan.Evidence == nil {
				a.Scan.Evidence = []api.EvidenceHint{}
			}
			if fb != nil {
				f := api.AlertFeedback(*fb)
				a.Feedback = &f
			}
			if err := json.Unmarshal(reasons, &a.Reasons); err != nil {
				return err
			}
			out = append(out, a)
		}
		return rows.Err()
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) PostAlertFeedback(w http.ResponseWriter, r *http.Request, id api.AlertId) {
	var in api.FeedbackInput
	if err := decode(r, &in); err != nil || (in.Feedback != "relevant" && in.Feedback != "irrelevant") {
		writeErr(w, http.StatusBadRequest, "error.bad_request", nil)
		return
	}
	err := s.tenant(r, func(tx pgx.Tx) error {
		var noticeID uuid.UUID
		var fit string
		err := tx.QueryRow(r.Context(), `UPDATE alerts SET feedback = $2 WHERE id = $1 RETURNING notice_id, fit`, id, string(in.Feedback)).
			Scan(&noticeID, &fit)
		if err != nil {
			return err
		}
		return emit(r, tx, "alert.feedback", "alert:"+id.String(), signals.Signal{Data: map[string]any{"feedback": string(in.Feedback),
			"fit": fit, "notice_id": noticeID.String()}})
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func analysisState(ctx context.Context, tx pgx.Tx, tenderID uuid.UUID) (api.Job, error) {
	j := api.Job{State: "no_documents", Stage: "stage.none"}
	var errRaw []byte
	err := tx.QueryRow(ctx, `SELECT state, stage, done, total, error FROM pipeline_jobs WHERE tender_id = $1
		ORDER BY created_at DESC LIMIT 1`, tenderID).Scan(&j.State, &j.Stage, &j.Done, &j.Total, &errRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return j, nil
	}
	if err != nil {
		return j, err
	}
	if errRaw != nil {
		var m api.Message
		if json.Unmarshal(errRaw, &m) == nil {
			j.Error = &m
		}
	}
	return j, nil
}

func (s *Server) loadTender(ctx context.Context, tx pgx.Tx, id uuid.UUID) (api.Tender, error) {
	var t api.Tender
	err := scanNotice(tx.QueryRow(ctx, `SELECT `+noticeCols+`, t.id, t.created_at, t.status, t.submitted_at FROM tenders t
		JOIN notices n ON n.id = t.notice_id WHERE t.id = $1`, id), &t.Notice, &t.Id, &t.CreatedAt, &t.Status, &t.SubmittedAt)
	if err != nil {
		return t, err
	}
	j, err := analysisState(ctx, tx, id)
	t.Analysis = j.State
	return t, err
}

func (s *Server) ListTenders(w http.ResponseWriter, r *http.Request) {
	out := []api.Tender{}
	err := s.tenant(r, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT t.id FROM tenders t JOIN notices n ON n.id = t.notice_id ORDER BY n.deadline_at NULLS LAST`)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		for _, id := range ids {
			t, err := s.loadTender(r.Context(), tx, id)
			if err != nil {
				return err
			}
			out = append(out, t)
		}
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) CreateTender(w http.ResponseWriter, r *http.Request) {
	var in api.CreateTender
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "error.bad_request", nil)
		return
	}
	var t api.Tender
	err := s.tenant(r, func(tx pgx.Tx) error {
		var id uuid.UUID
		err := tx.QueryRow(r.Context(), `INSERT INTO tenders (tenant_id, notice_id) SELECT $1, id FROM notices WHERE id = $2
			ON CONFLICT (tenant_id, notice_id) DO UPDATE SET notice_id = excluded.notice_id RETURNING id`,
			principal(r).TenantID, in.NoticeId).Scan(&id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE alerts SET feedback = 'relevant' WHERE notice_id = $1 AND feedback IS NULL`, in.NoticeId); err != nil {
			return err
		}
		if err := emit(r, tx, "tender.created", "tender:"+id.String(), signals.Signal{TenderID: &id,
			Data: map[string]any{"notice_id": in.NoticeId.String()}}); err != nil {
			return err
		}
		t, err = s.loadTender(r.Context(), tx, id)
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) tenderDetail(ctx context.Context, tx pgx.Tx, id uuid.UUID) (api.TenderDetail, error) {
	var d api.TenderDetail
	var err error
	if d.Tender, err = s.loadTender(ctx, tx, id); err != nil {
		return d, err
	}
	if d.Job, err = analysisState(ctx, tx, id); err != nil {
		return d, err
	}
	rows, err := tx.Query(ctx, `SELECT id, filename, mime, jsonb_array_length(pages), status, category FROM documents WHERE tender_id = $1 ORDER BY created_at`, id)
	if err != nil {
		return d, err
	}
	d.Documents, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (api.Document, error) {
		var doc api.Document
		err := r.Scan(&doc.Id, &doc.Filename, &doc.Mime, &doc.Pages, &doc.Status, &doc.Category)
		return doc, err
	})
	if err != nil {
		return d, err
	}
	rows, err = tx.Query(ctx, `SELECT f.id, f.kind, f.value, f.doc_id, d.filename, f.page, f.quote, f.confidence, f.needs_review,
		f.confirmed_by_user, f.model, f.prompt_version FROM tender_facts f JOIN documents d ON d.id = f.doc_id
		WHERE f.tender_id = $1 ORDER BY f.kind, f.page`, id)
	if err != nil {
		return d, err
	}
	d.Facts, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (api.Fact, error) {
		var f api.Fact
		var model, pv string
		err := r.Scan(&f.Id, &f.Kind, &f.Value, &f.Source.DocumentId, &f.Source.Filename, &f.Source.Page, &f.Source.Quote,
			&f.Confidence, &f.NeedsReview, &f.Confirmed, &model, &pv)
		f.Model, f.PromptVersion = &model, &pv
		return f, err
	})
	return d, err
}

func (s *Server) GetTender(w http.ResponseWriter, r *http.Request, id api.TenderId) {
	var d api.TenderDetail
	err := s.tenant(r, func(tx pgx.Tx) (err error) {
		d, err = s.tenderDetail(r.Context(), tx, id)
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

type upload struct {
	name string
	data []byte
}

func expand(name string, data []byte) []upload {
	if strings.ToLower(filepath.Ext(name)) != ".zip" {
		if parser.Supported(name) {
			return []upload{{name, data}}
		}
		return nil
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil
	}
	var out []upload
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !parser.Supported(f.Name) || f.UncompressedSize64 > maxUpload {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(rc, maxUpload))
		rc.Close()
		if err == nil {
			out = append(out, upload{filepath.Base(f.Name), b})
		}
	}
	return out
}

func readUploads(w http.ResponseWriter, r *http.Request) ([]upload, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "error.bad_request", nil)
		return nil, false
	}
	var files []upload
	for _, fh := range r.MultipartForm.File["files"] {
		f, err := fh.Open()
		if err != nil {
			continue
		}
		b, err := io.ReadAll(f)
		f.Close()
		if err == nil {
			files = append(files, expand(fh.Filename, b)...)
		}
	}
	if len(files) == 0 {
		writeErr(w, http.StatusBadRequest, "error.no_supported_files", nil)
		return nil, false
	}
	return files, true
}

func hasBudget(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (bool, error) {
	return llm.HasBudget(ctx, tx, tenantID)
}

func (s *Server) UploadDocuments(w http.ResponseWriter, r *http.Request, id api.TenderId) {
	files, ok := readUploads(w, r)
	if !ok {
		return
	}
	p := principal(r)
	var d api.TenderDetail
	budgetLeft := true
	err := s.tenant(r, func(tx pgx.Tx) (err error) {
		if budgetLeft, err = hasBudget(r.Context(), tx, p.TenantID); err != nil || !budgetLeft {
			return err
		}
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT exists(SELECT 1 FROM tenders WHERE id = $1)`, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errNotFound
		}
		for _, f := range files {
			ref, sum, err := s.Files.Put(p.TenantID, f.data)
			if err != nil {
				return err
			}
			var docID uuid.UUID
			err = tx.QueryRow(r.Context(), `INSERT INTO documents (tenant_id, tender_id, filename, mime, sha256, storage_ref)
				VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (tender_id, sha256) DO NOTHING RETURNING id`, p.TenantID, id, f.name, library.Mime(f.name), sum, ref).
				Scan(&docID)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if err := emit(r, tx, "doc.uploaded", "document:"+docID.String(), signals.Signal{TenderID: &id, DocumentID: &docID,
				Data: map[string]any{"filename": f.name, "bytes": len(f.data), "sha256": sum, "scope": "tender"}}); err != nil {
				return err
			}
		}
		if err := pipeline.Enqueue(r.Context(), tx, p.TenantID, id); err != nil {
			return err
		}
		if err := record(r, tx, "documents.upload", id.String(), signals.Signal{Kind: "analysis.requested", TenderID: &id,
			Subject: "tender:" + id.String(), Data: map[string]any{"files": len(files)}}); err != nil {
			return err
		}
		d, err = s.tenderDetail(r.Context(), tx, id)
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	if !budgetLeft {
		writeErr(w, http.StatusPaymentRequired, "error.budget_exceeded", nil)
		return
	}
	writeJSON(w, http.StatusAccepted, d)
}

func (s *Server) GetDocumentPage(w http.ResponseWriter, r *http.Request, tenderID api.TenderId, docID api.DocumentId, page int) {
	var out api.DocumentPage
	err := s.tenant(r, func(tx pgx.Tx) error {
		var pages []extract.Page
		if err := tx.QueryRow(r.Context(), `SELECT filename, pages FROM documents WHERE id = $1 AND tender_id = $2`, docID, tenderID).
			Scan(&out.Filename, &pages); err != nil {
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

func (s *Server) ConfirmFact(w http.ResponseWriter, r *http.Request, factID openapi_types.UUID) {
	err := s.tenant(r, func(tx pgx.Tx) error {
		var tenderID, docID uuid.UUID
		var kind string
		err := tx.QueryRow(r.Context(), `UPDATE tender_facts SET confirmed_by_user = true, needs_review = false WHERE id = $1
			RETURNING tender_id, doc_id, kind`, factID).Scan(&tenderID, &docID, &kind)
		if err != nil {
			return err
		}
		subject := "fact:" + factID.String()
		return emit(r, tx, "fact.confirmed", subject, signals.Signal{TenderID: &tenderID, DocumentID: &docID,
			Supersedes: signals.Resolve(r.Context(), tx, subject), Data: map[string]any{"kind": kind}})
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) GetChecklist(w http.ResponseWriter, r *http.Request, id api.TenderId) {
	var c api.Checklist
	err := s.tenant(r, func(tx pgx.Tx) (err error) {
		c, err = checklist.Load(r.Context(), tx, id)
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) ListForms(w http.ResponseWriter, r *http.Request, id api.TenderId) {
	out := []api.FormDraft{}
	err := s.tenant(r, func(tx pgx.Tx) error {
		requested := map[string]bool{}
		rows, err := tx.Query(r.Context(), `SELECT DISTINCT params->>'form' FROM requirements WHERE tender_id = $1 AND type = 'form'`, id)
		if err != nil {
			return err
		}
		kinds, err := pgx.CollectRows(rows, pgx.RowTo[*string])
		if err != nil {
			return err
		}
		for _, k := range kinds {
			if k != nil {
				requested[*k] = true
			}
		}
		pre, err := checklist.LoadPrefill(r.Context(), tx, id)
		if err != nil {
			return err
		}
		for _, k := range []api.FormKind{api.Eigenerklaerung, api.Referenzliste} {
			miss := forms.MissingFields(k, pre.Company, pre.References)
			if miss == nil {
				miss = []string{}
			}
			d := api.FormDraft{Kind: k, Requested: requested[string(k)], MissingFields: miss}
			if k == api.Eigenerklaerung {
				fields := append([]api.PrefilledField{}, pre.Fields...)
				d.Prefilled = &fields
			} else {
				refs := append([]api.Evidence{}, pre.Evidence...)
				d.References = &refs
			}
			out = append(out, d)
		}
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) DownloadForm(w http.ResponseWriter, r *http.Request, id api.TenderId, kind api.FormKind) {
	if kind != api.Eigenerklaerung && kind != api.Referenzliste {
		writeErr(w, http.StatusNotFound, "error.not_found", nil)
		return
	}
	var body []byte
	err := s.tenant(r, func(tx pgx.Tx) error {
		t, err := s.loadTender(r.Context(), tx, id)
		if err != nil {
			return err
		}
		pre, err := checklist.LoadPrefill(r.Context(), tx, id)
		if err != nil {
			return err
		}
		body, err = forms.Render("de", kind, forms.Tender{Title: t.Notice.Title, Buyer: t.Notice.Buyer, SourceID: t.Notice.SourceId}, pre.Company, pre.References)
		if err != nil {
			return err
		}
		return record(r, tx, "forms.export."+string(kind), id.String(), signals.Signal{Kind: "form.exported", TenderID: &id,
			Subject: "form:" + string(kind), Data: map[string]any{"form": string(kind), "references": len(pre.References),
				"prefilled": len(pre.Fields), "missing_fields": forms.MissingFields(kind, pre.Company, pre.References)}})
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", `attachment; filename="`+string(kind)+`-entwurf.docx"`)
	_, _ = w.Write(body)
}

func (s *Server) GetCompany(w http.ResponseWriter, r *http.Request) {
	var c api.Company
	err := s.tenant(r, func(tx pgx.Tx) (err error) {
		c, err = vault.GetCompany(r.Context(), tx)
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) PutCompany(w http.ResponseWriter, r *http.Request) {
	var c api.Company
	if err := decode(r, &c); err != nil || strings.TrimSpace(c.Name) == "" {
		writeErr(w, http.StatusBadRequest, "error.bad_request", nil)
		return
	}
	p := principal(r)
	err := s.tenant(r, func(tx pgx.Tx) error {
		if err := vault.PutCompany(r.Context(), tx, p.TenantID, c); err != nil {
			return err
		}
		return record(r, tx, "vault.company.update", "company", signals.Signal{Kind: "vault.updated",
			Data: map[string]any{"entity": "company", "op": "update"}})
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) ListCertificates(w http.ResponseWriter, r *http.Request) {
	var out []api.Certificate
	err := s.tenant(r, func(tx pgx.Tx) (err error) {
		out, err = vault.ListCertificates(r.Context(), tx)
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) CreateCertificate(w http.ResponseWriter, r *http.Request) {
	var in api.CertificateInput
	if err := decode(r, &in); err != nil || strings.TrimSpace(in.Type) == "" {
		writeErr(w, http.StatusBadRequest, "error.bad_request", nil)
		return
	}
	p := principal(r)
	var c api.Certificate
	err := s.tenant(r, func(tx pgx.Tx) (err error) {
		if c, err = vault.CreateCertificate(r.Context(), tx, p.TenantID, in); err != nil {
			return err
		}
		return record(r, tx, "vault.certificate.create", "certificate:"+c.Id.String(), signals.Signal{Kind: "vault.updated",
			Data: map[string]any{"entity": "certificate", "op": "create", "type": c.Type}})
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) DeleteCertificate(w http.ResponseWriter, r *http.Request, id api.Id) {
	s.deleteVault(w, r, "certificates", id)
}

func (s *Server) ListReferences(w http.ResponseWriter, r *http.Request) {
	var out []api.Reference
	err := s.tenant(r, func(tx pgx.Tx) (err error) {
		out, err = vault.ListReferences(r.Context(), tx)
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) CreateReference(w http.ResponseWriter, r *http.Request) {
	var in api.ReferenceInput
	if err := decode(r, &in); err != nil || strings.TrimSpace(in.ProjectName) == "" || strings.TrimSpace(in.Trade) == "" {
		writeErr(w, http.StatusBadRequest, "error.bad_request", nil)
		return
	}
	p := principal(r)
	var ref api.Reference
	err := s.tenant(r, func(tx pgx.Tx) (err error) {
		if ref, err = vault.CreateReference(r.Context(), tx, p.TenantID, in); err != nil {
			return err
		}
		return record(r, tx, "vault.reference.create", "reference:"+ref.Id.String(), signals.Signal{Kind: "vault.updated",
			Data: map[string]any{"entity": "reference", "op": "create"}})
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ref)
}

func (s *Server) DeleteReference(w http.ResponseWriter, r *http.Request, id api.Id) {
	s.deleteVault(w, r, "references", id)
}

func (s *Server) deleteVault(w http.ResponseWriter, r *http.Request, table string, id uuid.UUID) {
	err := s.tenant(r, func(tx pgx.Tx) error {
		ok, err := vault.Delete(r.Context(), tx, table, id)
		if err != nil {
			return err
		}
		if !ok {
			return errNotFound
		}
		return record(r, tx, "vault."+table+".delete", table+":"+id.String(), signals.Signal{Kind: "vault.updated",
			Data: map[string]any{"entity": table, "op": "delete"}})
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) GetUsage(w http.ResponseWriter, r *http.Request) {
	u := api.Usage{Events: []api.UsageEvent{}}
	err := s.tenant(r, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `SELECT budget_cents, coalesce((SELECT sum(cost_cents) FROM usage_events), 0) FROM tenants WHERE id = $1`,
			principal(r).TenantID).Scan(&u.BudgetCents, &u.UsedCents); err != nil {
			return err
		}
		rows, err := tx.Query(r.Context(), `SELECT tender_id, task, model, tokens_in, tokens_out, cost_cents, at FROM usage_events ORDER BY at DESC LIMIT 50`)
		if err != nil {
			return err
		}
		u.Events, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (api.UsageEvent, error) {
			var e api.UsageEvent
			err := r.Scan(&e.TenderId, &e.Task, &e.Model, &e.TokensIn, &e.TokensOut, &e.CostCents, &e.At)
			return e, err
		})
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) RunIngest(w http.ResponseWriter, r *http.Request) {
	if !s.AdminEnabled {
		writeErr(w, http.StatusForbidden, "error.forbidden", nil)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	res, err := ingest.Run(ctx, s.Store, s.Adapters)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.IngestResult{Fetched: res.Fetched, Created: res.Created, Alerts: res.Alerts})
}

func (s *Server) RunDigest(w http.ResponseWriter, r *http.Request) {
	if !s.AdminEnabled {
		writeErr(w, http.StatusForbidden, "error.forbidden", nil)
		return
	}
	n, err := alerts.Digest(r.Context(), s.Store, s.Mailer, s.AppURL)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.DigestResult{Sent: n})
}
