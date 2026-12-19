package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/extract"
	"github.com/welt-67/tender-assistant/internal/llm"
)

const PromptVersion = "extract_company_facts.v2"

var Kinds = map[string]bool{"certificate": true, "insurance": true, "reference": true, "turnover": true, "past_bid": true, "company": true}

const systemPrompt = `Du liest Unterlagen einer Baufirma (Zertifikate, Versicherungsbestätigungen, Referenzschreiben,
frühere Angebote, Handelsregisterauszüge, Stammdatenblätter) und extrahierst wiederverwendbare Nachweise. Antworte nur mit JSON:
{"facts":[{"kind":"<kind>","value":{...},"page":<Seitennummer>,"quote":"<wörtliches Zitat aus der Seite>","confidence":<0..1>}]}
Erlaubte kinds und value-Felder (Datumsangaben als YYYY-MM-DD, Beträge in Cent):
- certificate: {"type": string (z.B. "DIN 14675", "Handwerksrolle", "PQ-VOB"), "issuer": string, "validFrom": date, "validTo": date}
- insurance: {"kind": "Betriebshaftpflicht", "insurer": string, "coverageCents": int, "validTo": date}
- reference: {"projectName": string, "client": string, "trade": string, "valueCents": int, "finishedOn": date}
- turnover: {"year": int, "amountCents": int}
- past_bid: {"title": string, "buyer": string, "submittedOn": date, "valueCents": int, "cpv": [string]}
- company: Stammdaten der Firma selbst (nicht des Auftraggebers oder Ausstellers): {"name": string, "legalForm": string
  (Kurzform wie "GmbH"), "street": string, "zip": string, "city": string, "registerCourt": string, "registerNumber":
  string (z.B. "HRB 12345"), "vatId": string (USt-IdNr.), "taxNumber": string, "employees": int, "contactName": string,
  "contactEmail": string, "contactPhone": string}. Ein Fakt pro Dokument, mit allen gefundenen Feldern; Zitat = die
  aussagekräftigste Zeile.
Regeln: Das Zitat muss wörtlich auf der angegebenen Seite stehen. Erfinde nichts. Lass unbekannte Felder weg.
Wenn unsicher, setze confidence niedrig.`

var categoryOrder = []string{"past_bid", "reference", "insurance", "certificate"}

func Category(facts []extract.Fact) string {
	have := map[string]bool{}
	for _, f := range facts {
		have[f.Kind] = true
	}
	for _, c := range categoryOrder {
		if have[c] {
			return c
		}
	}
	return "other"
}

func Extract(ctx context.Context, gw *llm.Gateway, tx pgx.Tx, tenantID uuid.UUID, filename string, pages []extract.Page) ([]extract.Fact, string, error) {
	resp, err := gw.Call(ctx, tx, tenantID, nil, llm.Request{
		Task: "extract_company_facts", PromptVersion: PromptVersion, System: systemPrompt,
		Input: extract.BuildInput(filename, pages), JSON: true,
	})
	if err != nil {
		return nil, "", err
	}
	facts, err := extract.ValidateKinds(resp.Output, pages, Kinds)
	return facts, resp.Model, err
}

func Store(ctx context.Context, tx pgx.Tx, tenantID, docID uuid.UUID, facts []extract.Fact, model string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM document_facts WHERE doc_id = $1 AND adopted_id IS NULL`, docID); err != nil {
		return err
	}
	for _, f := range facts {
		value, _ := json.Marshal(f.Value)
		if _, err := tx.Exec(ctx, `INSERT INTO document_facts (tenant_id, doc_id, kind, value, page, quote, model, prompt_version,
			confidence, needs_review) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, tenantID, docID, f.Kind, value, f.Page, f.Quote,
			model, PromptVersion, f.Confidence, f.NeedsReview); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE documents SET category = $2 WHERE id = $1`, docID, Category(facts))
	return err
}

type fact struct {
	api.DocumentFact
	docStatus string
}

func orderBy(where string) string {
	if strings.Contains(where, "ORDER BY") {
		return ""
	}
	return ` ORDER BY f.kind, f.page`
}

func loadFacts(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]fact, error) {
	rows, err := tx.Query(ctx, `SELECT f.id, f.kind, f.value, f.doc_id, d.filename, f.page, f.quote, f.confidence, f.needs_review,
		f.adopted_id, d.status FROM document_facts f JOIN documents d ON d.id = f.doc_id `+where+orderBy(where), args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (fact, error) {
		var f fact
		err := r.Scan(&f.Id, &f.Kind, &f.Value, &f.Source.DocumentId, &f.Source.Filename, &f.Source.Page, &f.Source.Quote,
			&f.Confidence, &f.NeedsReview, &f.AdoptedId, &f.docStatus)
		return f, err
	})
}

func jobState(ctx context.Context, tx pgx.Tx, docID uuid.UUID) (api.AnalysisState, error) {
	var s api.AnalysisState
	err := tx.QueryRow(ctx, `SELECT state FROM pipeline_jobs WHERE document_id = $1 ORDER BY created_at DESC LIMIT 1`, docID).Scan(&s)
	if errors.Is(err, pgx.ErrNoRows) {
		return "done", nil
	}
	return s, err
}

func List(ctx context.Context, tx pgx.Tx, only *uuid.UUID) ([]api.LibraryDocument, error) {
	q := `SELECT d.id, d.filename, d.mime, jsonb_array_length(d.pages), d.status, d.category, d.created_at, d.tender_id, n.title,
		d.source_id, d.source_path, src.name, src.kind
		FROM documents d LEFT JOIN tenders t ON t.id = d.tender_id LEFT JOIN notices n ON n.id = t.notice_id
		LEFT JOIN document_sources src ON src.id = d.source_id`
	args := []any{}
	if only != nil {
		q += ` WHERE d.id = $1`
		args = append(args, *only)
	}
	rows, err := tx.Query(ctx, q+` ORDER BY d.created_at DESC, d.filename`, args...)
	if err != nil {
		return nil, err
	}
	docs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (api.LibraryDocument, error) {
		var d api.LibraryDocument
		var sourceID *uuid.UUID
		var sourcePath, sourceName, sourceKind *string
		err := r.Scan(&d.Id, &d.Filename, &d.Mime, &d.Pages, &d.Status, &d.Category, &d.CreatedAt, &d.TenderId, &d.TenderTitle,
			&sourceID, &sourcePath, &sourceName, &sourceKind)
		if sourceID != nil && sourcePath != nil {
			d.Origin = &api.DocumentOrigin{SourceId: *sourceID, Path: *sourcePath, SourceName: sourceName, Kind: sourceKind}
		}
		d.Facts = []api.DocumentFact{}
		return d, err
	})
	if err != nil {
		return nil, err
	}
	facts, err := loadFacts(ctx, tx, "")
	if err != nil {
		return nil, err
	}
	byDoc := map[uuid.UUID][]api.DocumentFact{}
	for _, f := range facts {
		byDoc[f.Source.DocumentId] = append(byDoc[f.Source.DocumentId], f.DocumentFact)
	}
	for i := range docs {
		if fs := byDoc[docs[i].Id]; fs != nil {
			docs[i].Facts = fs
		}
		if docs[i].TenderId != nil {
			docs[i].Analysis = "done"
			continue
		}
		if docs[i].Analysis, err = jobState(ctx, tx, docs[i].Id); err != nil {
			return nil, err
		}
	}
	return docs, nil
}

type Evidence struct {
	Certificates  []api.Certificate
	References    []api.Reference
	CoverageCents map[uuid.UUID]int64
	Sources       map[uuid.UUID]api.Source
	Texts         map[uuid.UUID]string
	Unsure        map[uuid.UUID]bool

	Turnover        []api.TurnoverYear
	TurnoverSources map[int]api.Source
	Company         api.Company
	CompanySources  map[string]api.Source
}

func (e Evidence) Source(id uuid.UUID) *api.Source {
	if s, ok := e.Sources[id]; ok {
		return &s
	}
	return nil
}

func str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func cents(v any) *int64 {
	switch n := v.(type) {
	case float64:
		c := int64(n)
		return &c
	case json.Number:
		if c, err := n.Int64(); err == nil {
			return &c
		}
	}
	return nil
}

func day(v any) *openapi_types.Date {
	t, err := time.Parse("2006-01-02", str(v))
	if err != nil {
		return nil
	}
	return &openapi_types.Date{Time: t}
}

func expiry(validTo *openapi_types.Date, now time.Time) api.CertificateExpiry {
	switch {
	case validTo == nil:
		return "no_expiry"
	case validTo.Time.Before(now):
		return "expired"
	case validTo.Time.Before(now.AddDate(0, 0, 90)):
		return "expiring_soon"
	}
	return "valid"
}

func docTexts(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]string, error) {
	rows, err := tx.Query(ctx, `SELECT d.id, coalesce(string_agg(p->>'text', E'\n' ORDER BY ord), '')
		FROM documents d LEFT JOIN LATERAL jsonb_array_elements(d.pages) WITH ORDINALITY AS x(p, ord) ON true
		WHERE d.tender_id IS NULL AND d.status = 'parsed' GROUP BY d.id`)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]string{}
	for rows.Next() {
		var id uuid.UUID
		var text string
		if err := rows.Scan(&id, &text); err != nil {
			rows.Close()
			return nil, err
		}
		out[id] = text
	}
	rows.Close()
	return out, rows.Err()
}

func setText(dst **string, key string, v map[string]any, field string, src api.Source, sources map[string]api.Source) {
	if *dst != nil && **dst != "" {
		return
	}
	if s := str(v[field]); s != "" {
		*dst = &s
		sources[key] = src
	}
}

func (e *Evidence) addCompany(v map[string]any, src api.Source) {
	c, s := &e.Company, e.CompanySources
	if c.Name == "" {
		if n := str(v["name"]); n != "" {
			c.Name = n
			s["vault.company.name"] = src
		}
	}
	setText(&c.LegalForm, "vault.company.legalForm", v, "legalForm", src, s)
	if c.Street == nil && str(v["street"]) != "" && str(v["zip"]) != "" && str(v["city"]) != "" {
		setText(&c.Street, "vault.company.address", v, "street", src, s)
		setText(&c.Zip, "vault.company.address", v, "zip", src, s)
		setText(&c.City, "vault.company.address", v, "city", src, s)
	}
	if c.RegisterNumber == nil && str(v["registerNumber"]) != "" {
		setText(&c.RegisterNumber, "vault.company.registerNumber", v, "registerNumber", src, s)
		setText(&c.RegisterCourt, "vault.company.registerNumber", v, "registerCourt", src, s)
	}
	setText(&c.VatId, "vault.company.vatId", v, "vatId", src, s)
	setText(&c.ContactName, "vault.company.contact", v, "contactName", src, s)
	setText(&c.ContactEmail, "vault.company.contact", v, "contactEmail", src, s)
	setText(&c.ContactPhone, "vault.company.contact", v, "contactPhone", src, s)
	if c.Employees == nil {
		if n := cents(v["employees"]); n != nil && *n > 0 {
			e := int(*n)
			c.Employees = &e
			s["vault.company.employees"] = src
		}
	}
}

func dedupKey(f fact) string {
	name := ""
	switch f.Kind {
	case "certificate":
		name = str(f.Value["type"])
	case "insurance":
		name = str(f.Value["kind"]) + str(f.Value["insurer"])
	case "reference":
		name = str(f.Value["projectName"])
	default:
		return ""
	}
	return f.Source.DocumentId.String() + "|" + string(f.Kind) + "|" + strings.ToLower(strings.Join(strings.Fields(name), " "))
}

func LoadEvidence(ctx context.Context, tx pgx.Tx, now time.Time) (Evidence, error) {
	e := Evidence{CoverageCents: map[uuid.UUID]int64{}, Sources: map[uuid.UUID]api.Source{}, Texts: map[uuid.UUID]string{}, Unsure: map[uuid.UUID]bool{},
		TurnoverSources: map[int]api.Source{}, CompanySources: map[string]api.Source{}}
	facts, err := loadFacts(ctx, tx, `WHERE f.adopted_id IS NULL AND d.status = 'parsed'
		AND f.kind IN ('certificate', 'insurance', 'reference', 'turnover', 'company') ORDER BY f.confidence DESC, d.created_at DESC`)
	if err != nil {
		return e, err
	}
	texts, err := docTexts(ctx, tx)
	if err != nil {
		return e, err
	}
	seen := map[string]bool{}
	for _, f := range facts {
		v := f.Value
		if f.NeedsReview && (f.Kind == "turnover" || f.Kind == "company") {
			continue
		}
		if key := dedupKey(f); key != "" {
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		switch f.Kind {
		case "certificate", "insurance":
			c := api.Certificate{Id: f.Id, Type: str(v["type"]), Issuer: str(v["issuer"]), ValidFrom: day(v["validFrom"]), ValidTo: day(v["validTo"])}
			if f.Kind == "insurance" {
				c.Type, c.Issuer = str(v["kind"]), str(v["insurer"])
				if c.Type == "" {
					c.Type = "Betriebshaftpflicht"
				}
				if cov := cents(v["coverageCents"]); cov != nil {
					e.CoverageCents[f.Id] = *cov
				}
			}
			if c.Type == "" {
				continue
			}
			c.Expiry = expiry(c.ValidTo, now)
			e.Certificates = append(e.Certificates, c)
		case "reference":
			name := str(v["projectName"])
			if name == "" {
				continue
			}
			client, trade := str(v["client"]), str(v["trade"])
			yes := true
			e.References = append(e.References, api.Reference{Id: f.Id, ProjectName: name, Client: client, Trade: trade,
				ValueCents: cents(v["valueCents"]), FinishedOn: day(v["finishedOn"]), ApprovedForSharing: &yes})
		case "turnover":
			year, amount := cents(v["year"]), cents(v["amountCents"])
			if year == nil || amount == nil || *amount <= 0 {
				continue
			}
			if _, dup := e.TurnoverSources[int(*year)]; dup {
				continue
			}
			e.Turnover = append(e.Turnover, api.TurnoverYear{Year: int(*year), AmountCents: *amount})
			e.TurnoverSources[int(*year)] = f.Source
			continue
		case "company":
			e.addCompany(v, f.Source)
			continue
		default:
			continue
		}
		e.Sources[f.Id] = f.Source
		e.Texts[f.Id] = texts[f.Source.DocumentId]
		if f.NeedsReview {
			e.Unsure[f.Id] = true
		}
	}
	sort.Slice(e.Turnover, func(i, j int) bool { return e.Turnover[i].Year < e.Turnover[j].Year })
	return e, nil
}

type PastBid struct {
	DocID        uuid.UUID
	Title, Buyer string
	CPV          []string
	At           *time.Time
}

func LoadPastBids(ctx context.Context, tx pgx.Tx) ([]PastBid, error) {
	facts, err := loadFacts(ctx, tx, `WHERE f.kind = 'past_bid'`)
	if err != nil {
		return nil, err
	}
	seen := map[uuid.UUID]bool{}
	var out []PastBid
	for _, f := range facts {
		if seen[f.Source.DocumentId] {
			continue
		}
		seen[f.Source.DocumentId] = true
		b := PastBid{DocID: f.Source.DocumentId, Title: str(f.Value["title"]), Buyer: str(f.Value["buyer"])}
		if b.Title == "" {
			b.Title = f.Source.Filename
		}
		if list, ok := f.Value["cpv"].([]any); ok {
			for _, c := range list {
				if s := str(c); s != "" {
					b.CPV = append(b.CPV, s)
				}
			}
		}
		if d := day(f.Value["submittedOn"]); d != nil {
			t := d.Time
			b.At = &t
		}
		out = append(out, b)
	}
	return out, nil
}

var ErrNotAdoptable = errors.New("library: fact cannot be adopted")

func Adopt(ctx context.Context, tx pgx.Tx, tenantID, factID uuid.UUID) (api.AdoptResult, error) {
	facts, err := loadFacts(ctx, tx, `WHERE f.id = $1`, factID)
	if err != nil {
		return api.AdoptResult{}, err
	}
	if len(facts) == 0 {
		return api.AdoptResult{}, pgx.ErrNoRows
	}
	f := facts[0]
	if f.AdoptedId != nil {
		return api.AdoptResult{}, ErrNotAdoptable
	}
	origin := fmt.Sprintf("Aus %s, S. %d", f.Source.Filename, f.Source.Page)
	v := f.Value
	var res api.AdoptResult
	switch f.Kind {
	case "certificate", "insurance":
		typ, issuer := str(v["type"]), str(v["issuer"])
		note := origin
		if f.Kind == "insurance" {
			typ, issuer = str(v["kind"]), str(v["insurer"])
			if typ == "" {
				typ = "Betriebshaftpflicht"
			}
			if cov := cents(v["coverageCents"]); cov != nil {
				note = fmt.Sprintf("Deckungssumme %d EUR. %s", *cov/100, origin)
			}
		}
		if typ == "" {
			return res, ErrNotAdoptable
		}
		err = tx.QueryRow(ctx, `INSERT INTO vault_certificates (tenant_id, type, issuer, valid_from, valid_to, note)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, tenantID, typ, issuer, dateOrNil(day(v["validFrom"])), dateOrNil(day(v["validTo"])), note).Scan(&res.Id)
		res.Kind = "certificate"
	case "reference":
		name := str(v["projectName"])
		if name == "" {
			return res, ErrNotAdoptable
		}
		trade := str(v["trade"])
		if trade == "" {
			trade = "Sonstiges"
		}
		err = tx.QueryRow(ctx, `INSERT INTO vault_references (tenant_id, project_name, client, trade, value_cents, finished_on, description)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, tenantID, name, str(v["client"]), trade, cents(v["valueCents"]),
			dateOrNil(day(v["finishedOn"])), origin).Scan(&res.Id)
		res.Kind = "reference"
	default:
		return res, ErrNotAdoptable
	}
	if err != nil {
		return res, err
	}
	_, err = tx.Exec(ctx, `UPDATE document_facts SET adopted_id = $2 WHERE id = $1`, factID, res.Id)
	return res, err
}

func dateOrNil(d *openapi_types.Date) *time.Time {
	if d == nil {
		return nil
	}
	return &d.Time
}
