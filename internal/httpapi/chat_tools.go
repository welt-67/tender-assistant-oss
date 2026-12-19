package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/auth"
	"github.com/welt-67/tender-assistant/internal/checklist"
	"github.com/welt-67/tender-assistant/pkg/agent"
)

func schema(props string, required ...string) json.RawMessage {
	req, _ := json.Marshal(append([]string{}, required...))
	return json.RawMessage(`{"type":"object","properties":{` + props + `},"required":` + string(req) + `,"additionalProperties":false}`)
}

func args[T any](raw json.RawMessage) (T, error) {
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, agent.Refuse("The arguments are not valid JSON for this tool: %v", err)
	}
	return v, nil
}

func tenderArg(raw *string, scope *uuid.UUID) (uuid.UUID, error) {
	if raw != nil && *raw != "" {
		id, err := uuid.Parse(*raw)
		if err != nil {
			return uuid.Nil, agent.Refuse("tender_id must be a UUID from list_tenders.")
		}
		return id, nil
	}
	if scope != nil {
		return *scope, nil
	}
	return uuid.Nil, agent.Refuse("No tender_id given and the user is not looking at a tender. Call list_tenders first.")
}

func notFound(err error, what string) error {
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, errNotFound) {
		return agent.Refuse("%s not found.", what)
	}
	return err
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

const tenderIDProp = `"tender_id":{"type":"string","description":"Tender UUID; omit to use the tender the user is looking at"}`

func (s *Server) chatTools(p auth.Principal, scope *uuid.UUID) []*agent.Tool {
	inTenant := func(ctx context.Context, fn func(pgx.Tx) error) error { return s.Store.Tenant(ctx, p.TenantID, fn) }

	listTenders := &agent.Tool{
		ToolSpec: agent.ToolSpec{Name: "list_tenders",
			Description: "List the firm's tenders (bids in preparation, submitted, won, lost, dropped) with deadline and status.",
			Parameters: schema(`"status":{"type":"string","enum":["preparing","submitted","won","lost","dropped","any"]},` +
				`"due_within_days":{"type":"integer","minimum":0,"description":"Only tenders whose submission deadline is within this many days from today"},` +
				`"query":{"type":"string","description":"Words in title or buyer"}`)},
		Run: func(ctx context.Context, raw json.RawMessage) (any, error) {
			a, err := args[struct {
				Status        string `json:"status"`
				DueWithinDays *int   `json:"due_within_days"`
				Query         string `json:"query"`
			}](raw)
			if err != nil {
				return nil, err
			}
			type row struct {
				ID       uuid.UUID  `json:"tender_id"`
				Title    string     `json:"title"`
				Buyer    string     `json:"buyer"`
				Deadline *time.Time `json:"deadline,omitempty"`
				Status   string     `json:"status"`
				Analysis string     `json:"analysis"`
			}
			var out []row
			err = inTenant(ctx, func(tx pgx.Tx) error {
				rows, err := tx.Query(ctx, `SELECT t.id FROM tenders t JOIN notices n ON n.id = t.notice_id
					WHERE ($1 = '' OR $1 = 'any' OR t.status = $1)
					  AND ($2::int IS NULL OR (n.deadline_at >= now() AND n.deadline_at < now() + make_interval(days => $2::int)))
					  AND ($3 = '' OR n.title ILIKE '%' || $3 || '%' OR n.buyer ILIKE '%' || $3 || '%')
					ORDER BY n.deadline_at NULLS LAST LIMIT 30`, a.Status, a.DueWithinDays, a.Query)
				if err != nil {
					return err
				}
				ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
				if err != nil {
					return err
				}
				for _, id := range ids {
					t, err := s.loadTender(ctx, tx, id)
					if err != nil {
						return err
					}
					out = append(out, row{ID: t.Id, Title: t.Notice.Title, Buyer: t.Notice.Buyer, Deadline: t.Notice.DeadlineAt,
						Status: string(t.Status), Analysis: string(t.Analysis)})
				}
				return nil
			})
			return map[string]any{"tenders": out, "count": len(out)}, err
		},
	}

	getTender := &agent.Tool{
		ToolSpec: agent.ToolSpec{Name: "get_tender",
			Description: "One tender: header, its documents, and the facts extracted from them (deadlines, requirements, values) with document, page and quote.",
			Parameters:  schema(tenderIDProp)},
		Run: func(ctx context.Context, raw json.RawMessage) (any, error) {
			a, err := args[struct {
				TenderID *string `json:"tender_id"`
			}](raw)
			if err != nil {
				return nil, err
			}
			id, err := tenderArg(a.TenderID, scope)
			if err != nil {
				return nil, err
			}
			var d api.TenderDetail
			if err := inTenant(ctx, func(tx pgx.Tx) error { d, err = s.tenderDetail(ctx, tx, id); return err }); err != nil {
				return nil, notFound(err, "Tender")
			}
			type fact struct {
				Kind        string `json:"kind"`
				Value       any    `json:"value"`
				Document    string `json:"document"`
				Page        int    `json:"page"`
				Quote       string `json:"quote"`
				NeedsReview bool   `json:"needs_review,omitempty"`
			}
			facts := make([]fact, 0, len(d.Facts))
			for _, f := range d.Facts {
				facts = append(facts, fact{Kind: string(f.Kind), Value: f.Value, Document: f.Source.Filename, Page: f.Source.Page,
					Quote: clip(f.Source.Quote, 200), NeedsReview: f.NeedsReview})
			}
			type doc struct {
				ID       uuid.UUID `json:"document_id"`
				Filename string    `json:"filename"`
				Pages    int       `json:"pages"`
			}
			docs := make([]doc, 0, len(d.Documents))
			for _, x := range d.Documents {
				docs = append(docs, doc{ID: x.Id, Filename: x.Filename, Pages: x.Pages})
			}
			return map[string]any{"tender_id": d.Tender.Id, "title": d.Tender.Notice.Title, "buyer": d.Tender.Notice.Buyer,
				"deadline": d.Tender.Notice.DeadlineAt, "status": d.Tender.Status, "documents": docs, "facts": facts}, nil
		},
	}

	getChecklist := &agent.Tool{
		ToolSpec: agent.ToolSpec{Name: "get_checklist",
			Description: "Readiness checklist of a tender: each requirement (certificates, references, turnover, forms), whether the firm's vault covers it, and what is missing.",
			Parameters:  schema(tenderIDProp)},
		Run: func(ctx context.Context, raw json.RawMessage) (any, error) {
			a, err := args[struct {
				TenderID *string `json:"tender_id"`
			}](raw)
			if err != nil {
				return nil, err
			}
			id, err := tenderArg(a.TenderID, scope)
			if err != nil {
				return nil, err
			}
			var c api.Checklist
			err = inTenant(ctx, func(tx pgx.Tx) error {
				if _, err := s.loadTender(ctx, tx, id); err != nil {
					return err
				}
				c, err = checklist.Load(ctx, tx, id)
				return err
			})
			return c, notFound(err, "Tender")
		},
	}

	searchDocuments := &agent.Tool{
		ToolSpec: agent.ToolSpec{Name: "search_documents",
			Description: "Full-text search over the pages of tender documents and the firm's document library (certificates, past bids). Returns the best pages with a snippet.",
			Parameters: schema(`"query":{"type":"string","description":"Search words, German"},`+tenderIDProp+
				`,"library":{"type":"boolean","description":"Search only the firm's own library documents"}`, "query")},
		Run: func(ctx context.Context, raw json.RawMessage) (any, error) {
			a, err := args[struct {
				Query    string  `json:"query"`
				TenderID *string `json:"tender_id"`
				Library  bool    `json:"library"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(a.Query) == "" {
				return nil, agent.Refuse("query must not be empty.")
			}
			var tender *uuid.UUID
			if a.TenderID != nil && *a.TenderID != "" {
				id, err := tenderArg(a.TenderID, nil)
				if err != nil {
					return nil, err
				}
				tender = &id
			}
			type hit struct {
				DocumentID uuid.UUID  `json:"document_id"`
				Filename   string     `json:"filename"`
				TenderID   *uuid.UUID `json:"tender_id,omitempty"`
				Page       int        `json:"page"`
				Snippet    string     `json:"snippet"`
			}
			var hits []hit
			err = inTenant(ctx, func(tx pgx.Tx) error {
				rows, err := tx.Query(ctx, `WITH q AS (
						SELECT to_tsquery('german', nullif(replace(websearch_to_tsquery('german', $1)::text, ' & ', ' | '), '')) AS q)
					SELECT d.id, d.filename, d.tender_id, (p->>'page')::int,
						ts_headline('german', p->>'text', q.q, 'MaxWords=45, MinWords=20, StartSel=«, StopSel=»')
					FROM documents d CROSS JOIN LATERAL jsonb_array_elements(d.pages) p, q
					WHERE q.q IS NOT NULL AND to_tsvector('german', p->>'text') @@ q.q
					  AND ($2::uuid IS NULL OR d.tender_id = $2) AND (NOT $3 OR d.tender_id IS NULL)
					ORDER BY ts_rank(to_tsvector('german', p->>'text'), q.q) DESC LIMIT 8`, a.Query, tender, a.Library)
				if err != nil {
					return err
				}
				hits, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (hit, error) {
					var h hit
					return h, r.Scan(&h.DocumentID, &h.Filename, &h.TenderID, &h.Page, &h.Snippet)
				})
				return err
			})
			return map[string]any{"hits": hits, "count": len(hits)}, err
		},
	}

	readPage := &agent.Tool{
		ToolSpec: agent.ToolSpec{Name: "read_page",
			Description: "Full text of one page of a document.",
			Parameters:  schema(`"document_id":{"type":"string"},"page":{"type":"integer","minimum":1}`, "document_id", "page")},
		Run: func(ctx context.Context, raw json.RawMessage) (any, error) {
			a, err := args[struct {
				DocumentID string `json:"document_id"`
				Page       int    `json:"page"`
			}](raw)
			if err != nil {
				return nil, err
			}
			id, err := uuid.Parse(a.DocumentID)
			if err != nil {
				return nil, agent.Refuse("document_id must be a UUID from get_tender or search_documents.")
			}
			var filename, text string
			err = inTenant(ctx, func(tx pgx.Tx) error {
				return tx.QueryRow(ctx, `SELECT d.filename, p->>'text' FROM documents d CROSS JOIN LATERAL jsonb_array_elements(d.pages) p
					WHERE d.id = $1 AND (p->>'page')::int = $2`, id, a.Page).Scan(&filename, &text)
			})
			if err != nil {
				return nil, notFound(err, "Page")
			}
			return map[string]any{"document_id": id, "filename": filename, "page": a.Page, "text": clip(text, 6000)}, nil
		},
	}

	setStatus := &agent.Tool{
		ToolSpec: agent.ToolSpec{Name: "set_tender_status",
			Description: "Change a tender's status, e.g. mark it as submitted after the user sent the bid, or as won or lost. The user confirms in the app before it runs.",
			Parameters:  schema(tenderIDProp+`,"status":{"type":"string","enum":["preparing","submitted","won","lost","dropped"]}`, "status")},
		Mutates: true,
		Run: func(ctx context.Context, raw json.RawMessage) (any, error) {
			a, err := args[struct {
				TenderID *string          `json:"tender_id"`
				Status   api.TenderStatus `json:"status"`
			}](raw)
			if err != nil {
				return nil, err
			}
			if !tenderStatuses[a.Status] {
				return nil, agent.Refuse("Unknown status %q.", a.Status)
			}
			id, err := tenderArg(a.TenderID, scope)
			if err != nil {
				return nil, err
			}
			t, err := s.setTenderStatus(ctx, p, id, a.Status)
			if err != nil {
				return nil, notFound(err, "Tender")
			}
			return map[string]any{"tender_id": t.Id, "title": t.Notice.Title, "status": t.Status}, nil
		},
	}

	return []*agent.Tool{listTenders, getTender, getChecklist, searchDocuments, readPage, setStatus}
}
