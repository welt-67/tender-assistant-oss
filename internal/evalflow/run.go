package evalflow

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/welt-67/tender-assistant/internal/api"
)

type Expected struct {
	GeneratedFor string `json:"generatedFor"`
	Alerts       struct {
		Relevant   []string `json:"relevant"`
		Irrelevant []string `json:"irrelevant"`
	} `json:"alerts"`
	Library []struct {
		File     string         `json:"file"`
		Category string         `json:"category"`
		Facts    []ExpectedFact `json:"facts"`
	} `json:"library"`
	Tenders []struct {
		Notice        string         `json:"notice"`
		File          string         `json:"file"`
		Format        string         `json:"format"`
		Facts         []ExpectedFact `json:"facts"`
		Referenzliste *struct {
			Contains []string `json:"contains"`
			Excludes []string `json:"excludes"`
			Why      string   `json:"why"`
		} `json:"referenzliste"`
		Checklist struct {
			Overall string `json:"overall"`
			Items   []struct {
				Key    string `json:"key"`
				Status string `json:"status"`
				Why    string `json:"why"`
			} `json:"items"`
		} `json:"checklist"`
	} `json:"tenders"`
	Forms struct {
		MissingFieldsWithoutTyping []string `json:"missingFieldsWithoutTyping"`
		EigenerklaerungMustContain []string `json:"eigenerklaerungMustContain"`
	} `json:"forms"`
}

type ExpectedFact struct {
	Kind        string         `json:"kind"`
	Critical    bool           `json:"critical"`
	Unsupported bool           `json:"unsupported"`
	Note        string         `json:"note"`
	Match       map[string]any `json:"match"`
}

type CompanyFile struct {
	Tenant  string      `json:"tenant"`
	Company api.Company `json:"company"`
	Profile api.Profile `json:"profile"`
}

type Config struct {
	BaseURL string
	Tenant  string
	DataDir string
	Format  string
	Timeout time.Duration
	Log     func(format string, args ...any)
}

type Results struct {
	StartedAt    time.Time        `json:"startedAt"`
	Duration     string           `json:"duration"`
	Format       string           `json:"format"`
	Provider     string           `json:"provider"`
	GeneratedFor string           `json:"generatedFor"`
	Alerts       AlertResult      `json:"alerts"`
	Library      []DocResult      `json:"library"`
	Tenders      []TenderResult   `json:"tenders"`
	Usage        UsageResult      `json:"usage"`
	Scores       map[string]Score `json:"scores"`
	Problems     []string         `json:"problems"`
}

type Score struct {
	Hit   int     `json:"hit"`
	Total int     `json:"total"`
	Rate  float64 `json:"rate"`
}

func score(hit, total int) Score {
	s := Score{Hit: hit, Total: total}
	if total > 0 {
		s.Rate = float64(hit) / float64(total)
	}
	return s
}

type AlertResult struct {
	Found  map[string]string `json:"found"`
	Missed []string          `json:"missed"`
	Wrong  []string          `json:"wrong"`
	Scan   map[string]any    `json:"scan"`
}

type FactCheck struct {
	Expected    ExpectedFact   `json:"expected"`
	Found       bool           `json:"found"`
	Got         map[string]any `json:"got,omitempty"`
	Diff        []string       `json:"diff,omitempty"`
	Page        int            `json:"page,omitempty"`
	Quote       string         `json:"quote,omitempty"`
	NeedsReview bool           `json:"needsReview,omitempty"`
}

type ExtraFact struct {
	Kind  string         `json:"kind"`
	Value map[string]any `json:"value"`
	Page  int            `json:"page"`
	Quote string         `json:"quote"`
}

type DocResult struct {
	File         string      `json:"file"`
	Analysis     string      `json:"analysis"`
	Category     string      `json:"category"`
	WantCategory string      `json:"wantCategory"`
	Facts        []FactCheck `json:"facts"`
	Extra        []ExtraFact `json:"extra"`
	BadSources   []string    `json:"badSources"`
}

type ChecklistCheck struct {
	Candidates []string `json:"candidates,omitempty"`
	Key        string   `json:"key"`
	Want       string   `json:"want"`
	Got        string   `json:"got"`
	Why        string   `json:"why,omitempty"`
	Detail     string   `json:"detail,omitempty"`
}

type TenderResult struct {
	Notice        string           `json:"notice"`
	TenderID      string           `json:"tenderId,omitempty"`
	Title         string           `json:"title"`
	File          string           `json:"file"`
	Reached       bool             `json:"reached"`
	Analysis      string           `json:"analysis"`
	Error         string           `json:"error,omitempty"`
	Seconds       float64          `json:"seconds"`
	Facts         []FactCheck      `json:"facts"`
	Extra         []ExtraFact      `json:"extra"`
	BadSources    []string         `json:"badSources"`
	Checklist     []ChecklistCheck `json:"checklist"`
	ExtraItems    []ChecklistCheck `json:"extraItems"`
	Overall       string           `json:"overall"`
	WantOverall   string           `json:"wantOverall"`
	Forms         []api.FormDraft  `json:"forms"`
	FormsHaveName bool             `json:"formsHaveName"`
	FormProblems  []string         `json:"formProblems"`
	FormsComplete bool             `json:"formsComplete"`
	Prefilled     int              `json:"prefilled"`
	ReviewLeft    []string         `json:"reviewLeft"`
	Ready         bool             `json:"ready"`
	CostCents     float64          `json:"costCents"`
}

type UsageResult struct {
	UsedCents   float64        `json:"usedCents"`
	BudgetCents int64          `json:"budgetCents"`
	Calls       int            `json:"calls"`
	TokensIn    int            `json:"tokensIn"`
	TokensOut   int            `json:"tokensOut"`
	Models      map[string]int `json:"models"`
}

type client struct {
	cfg  Config
	http *http.Client
}

func (c client) do(ctx context.Context, method, path string, body io.Reader, contentType string, out any) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.BaseURL+"/api"+path, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("X-Dev-Tenant", c.cfg.Tenant)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		return res.StatusCode, b, fmt.Errorf("%s %s: status %d: %.300s", method, path, res.StatusCode, b)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return res.StatusCode, b, fmt.Errorf("%s %s: %w", method, path, err)
		}
	}
	return res.StatusCode, b, nil
}

func (c client) json(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	ct := ""
	if in != nil {
		b, _ := json.Marshal(in)
		body, ct = bytes.NewReader(b), "application/json"
	}
	_, _, err := c.do(ctx, method, path, body, ct, out)
	return err
}

func (c client) upload(ctx context.Context, path string, files []string, out any) error {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		fw, _ := mw.CreateFormFile("files", filepath.Base(f))
		_, _ = fw.Write(b)
	}
	_ = mw.Close()
	_, _, err := c.do(ctx, "POST", path, &body, mw.FormDataContentType(), out)
	return err
}

var spaces = regexp.MustCompile(`\s+`)

func norm(s string) string { return strings.TrimSpace(spaces.ReplaceAllString(s, " ")) }

func Run(ctx context.Context, cfg Config) (*Results, error) {
	if cfg.Log == nil {
		cfg.Log = func(string, ...any) {}
	}
	c := client{cfg: cfg, http: &http.Client{Timeout: 5 * time.Minute}}
	var exp Expected
	var comp CompanyFile
	for name, v := range map[string]any{"expected.json": &exp, "company.json": &comp} {
		b, err := os.ReadFile(filepath.Join(cfg.DataDir, name))
		if err != nil {
			return nil, fmt.Errorf("%w (run scripts/eval/generate.py first)", err)
		}
		if err := json.Unmarshal(b, v); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	r := &Results{StartedAt: time.Now(), Format: cfg.Format, GeneratedFor: exp.GeneratedFor, Scores: map[string]Score{}}
	if exp.GeneratedFor != time.Now().Format("2006-01-02") {
		r.Problems = append(r.Problems, fmt.Sprintf("documents were generated for %s, not today; re-run the generator so relative dates line up", exp.GeneratedFor))
	}
	defer func() { r.Duration = time.Since(r.StartedAt).Round(time.Second).String() }()

	var existing []api.LibraryDocument
	var certs []api.Certificate
	if err := c.json(ctx, "GET", "/documents", nil, &existing); err != nil {
		return nil, fmt.Errorf("API not reachable at %s: %w", cfg.BaseURL, err)
	}
	if err := c.json(ctx, "GET", "/vault/certificates", nil, &certs); err != nil {
		return nil, err
	}
	if len(existing) > 0 || len(certs) > 0 {
		return nil, fmt.Errorf("tenant %q already has %d documents and %d certificates; start from empty data (make reset, then make eval-up)",
			cfg.Tenant, len(existing), len(certs))
	}

	cfg.Log("profile + ingest")
	if err := c.json(ctx, "PUT", "/profile", comp.Profile, nil); err != nil {
		return r, err
	}
	if err := c.json(ctx, "POST", "/admin/ingest", nil, nil); err != nil {
		return r, fmt.Errorf("ingest (the stack needs ADMIN_ENABLED=true): %w", err)
	}
	var alerts []api.Alert
	if err := c.json(ctx, "GET", "/alerts", nil, &alerts); err != nil {
		return r, err
	}
	bySource := map[string]api.Alert{}
	r.Alerts.Found = map[string]string{}
	for _, a := range alerts {
		bySource[a.Notice.SourceId] = a
		if strings.HasPrefix(a.Notice.SourceId, "EVAL-") {
			r.Alerts.Found[a.Notice.SourceId] = string(a.Fit)
		}
	}
	hit := 0
	for _, id := range exp.Alerts.Relevant {
		if _, ok := bySource[id]; ok {
			hit++
		} else {
			r.Alerts.Missed = append(r.Alerts.Missed, id)
		}
	}
	r.Scores["alerts_recall"] = score(hit, len(exp.Alerts.Relevant))
	clean := 0
	for _, id := range exp.Alerts.Irrelevant {
		if _, ok := bySource[id]; ok {
			r.Alerts.Wrong = append(r.Alerts.Wrong, id)
		} else {
			clean++
		}
	}
	r.Scores["alerts_irrelevant_filtered"] = score(clean, len(exp.Alerts.Irrelevant))

	cfg.Log("library upload")
	var libFiles []string
	for _, l := range exp.Library {
		libFiles = append(libFiles, filepath.Join(cfg.DataDir, "library", l.File+"."+cfg.Format))
	}
	if err := c.upload(ctx, "/documents", libFiles, nil); err != nil {
		return r, err
	}
	docs, err := waitLibrary(ctx, c, len(libFiles), cfg.Timeout)
	if err != nil {
		r.Problems = append(r.Problems, err.Error())
	}
	docByName := map[string]api.LibraryDocument{}
	for _, d := range docs {
		docByName[strings.TrimSuffix(d.Filename, filepath.Ext(d.Filename))] = d
	}
	pages := pageCache{c: c, cache: map[string]string{}}
	catHit, libHit, libTotal, unsupported := 0, 0, 0, 0
	srcOK, srcTotal := 0, 0
	for _, l := range exp.Library {
		d, ok := docByName[l.File]
		dr := DocResult{File: l.File, WantCategory: l.Category}
		if !ok {
			dr.Analysis = "not uploaded"
		} else {
			dr.Analysis, dr.Category = string(d.Analysis), string(d.Category)
		}
		if dr.Category == l.Category {
			catHit++
		}
		var got []genericFact
		for _, f := range d.Facts {
			got = append(got, genericFact{Kind: string(f.Kind), Value: f.Value, Source: f.Source, NeedsReview: f.NeedsReview})
			srcTotal++
			if pages.contains(ctx, "/documents/"+f.Source.DocumentId.String(), f.Source.Page, f.Source.Quote) {
				srcOK++
			} else {
				dr.BadSources = append(dr.BadSources, fmt.Sprintf("%s p.%d: %q", f.Kind, f.Source.Page, f.Source.Quote))
			}
		}
		dr.Facts, dr.Extra = matchFacts(l.Facts, got)
		for _, fc := range dr.Facts {
			if fc.Expected.Unsupported {
				unsupported++
				continue
			}
			libTotal++
			if fc.Found {
				libHit++
			}
		}
		r.Library = append(r.Library, dr)
	}
	r.Scores["library_category"] = score(catHit, len(exp.Library))
	r.Scores["library_facts_recall"] = score(libHit, libTotal)
	r.Scores["library_unsupported_facts"] = score(0, unsupported)

	critHit, critTotal, allHit, allTotal, extra, got := 0, 0, 0, 0, 0, 0
	clHit, clTotal, overallHit, formsClean, ready := 0, 0, 0, 0, 0
	for _, et := range exp.Tenders {
		tr := TenderResult{Notice: et.Notice, WantOverall: et.Checklist.Overall}
		for _, ef := range et.Facts {
			tr.Facts = append(tr.Facts, FactCheck{Expected: ef})
		}
		a, ok := bySource[et.Notice]
		if !ok {
			tr.Error = "notice not in the inbox, so the user cannot open it"
			for _, ef := range et.Facts {
				if ef.Critical {
					critTotal++
				}
				allTotal++
			}
			r.Tenders = append(r.Tenders, tr)
			continue
		}
		tr.Reached, tr.Title = true, a.Notice.Title
		cfg.Log("tender %s", et.Notice)
		var t api.Tender
		if err := c.json(ctx, "POST", "/tenders", api.CreateTender{NoticeId: a.Notice.Id}, &t); err != nil {
			tr.Error = err.Error()
			r.Tenders = append(r.Tenders, tr)
			continue
		}
		tr.TenderID = t.Id.String()
		format := cfg.Format
		if format == "pdf" {
			format = et.Format
		}
		tr.File = et.File + "." + format
		start := time.Now()
		if err := c.upload(ctx, "/tenders/"+t.Id.String()+"/documents", []string{filepath.Join(cfg.DataDir, "tenders", et.Notice, tr.File)}, nil); err != nil {
			tr.Error = err.Error()
			r.Tenders = append(r.Tenders, tr)
			continue
		}
		detail, err := waitTender(ctx, c, t.Id.String(), cfg.Timeout)
		tr.Seconds = time.Since(start).Seconds()
		if err != nil {
			tr.Error = err.Error()
		}
		tr.Analysis = string(detail.Job.State)
		if detail.Job.Error != nil {
			tr.Error = detail.Job.Error.Key
		}
		var facts []genericFact
		for _, f := range detail.Facts {
			facts = append(facts, genericFact{Kind: string(f.Kind), Value: f.Value, Source: f.Source, NeedsReview: f.NeedsReview})
			srcTotal++
			if pages.contains(ctx, "/tenders/"+t.Id.String()+"/documents/"+f.Source.DocumentId.String(), f.Source.Page, f.Source.Quote) {
				srcOK++
			} else {
				tr.BadSources = append(tr.BadSources, fmt.Sprintf("%s p.%d: %q", f.Kind, f.Source.Page, f.Source.Quote))
			}
		}
		got += len(facts)
		tr.Facts, tr.Extra = matchFacts(et.Facts, facts)
		extra += len(tr.Extra)
		for _, fc := range tr.Facts {
			allTotal++
			if fc.Found {
				allHit++
			}
			if fc.Expected.Critical {
				critTotal++
				if fc.Found {
					critHit++
				}
			}
		}

		var cl api.Checklist
		if err := c.json(ctx, "GET", "/tenders/"+t.Id.String()+"/checklist", nil, &cl); err != nil {
			tr.Error = err.Error()
		}
		tr.Overall = string(cl.Overall)
		if tr.Overall == et.Checklist.Overall {
			overallHit++
		}
		used := make([]bool, len(cl.Items))
		for _, want := range et.Checklist.Items {
			cc := ChecklistCheck{Key: want.Key, Want: want.Status, Got: "not listed", Why: want.Why}
			for i, it := range cl.Items {
				if !used[i] && keyMatches(want.Key, checklistKey(it)) {
					used[i] = true
					cc.Got, cc.Detail, cc.Candidates = string(it.Status), it.Detail.Key, candidateLines(it)
					break
				}
			}
			clTotal++
			if cc.Got == cc.Want {
				clHit++
			}
			tr.Checklist = append(tr.Checklist, cc)
		}
		for i, it := range cl.Items {
			if !used[i] {
				tr.ExtraItems = append(tr.ExtraItems, ChecklistCheck{Key: checklistKey(it), Got: string(it.Status), Detail: it.Detail.Key})
			}
		}

		if err := c.json(ctx, "GET", "/tenders/"+t.Id.String()+"/forms", nil, &tr.Forms); err != nil {
			tr.Error = err.Error()
		}
		checkForms(ctx, c, &tr, t.Id.String(), exp, et.Referenzliste, comp)
		if tr.FormsComplete {
			formsClean++
		}
		tr.ReviewLeft = reviewLeft(detail, cl, tr.Prefilled)
		itemsRight := tr.Overall == et.Checklist.Overall
		for _, cc := range tr.Checklist {
			itemsRight = itemsRight && cc.Got == cc.Want
		}
		tr.Ready = tr.FormsComplete && itemsRight
		if tr.Ready {
			ready++
		}
		r.Tenders = append(r.Tenders, tr)
	}
	r.Scores["tender_critical_recall"] = score(critHit, critTotal)
	r.Scores["tender_all_facts_recall"] = score(allHit, allTotal)
	r.Scores["tender_facts_precision"] = score(got-extra, got)
	r.Scores["sources_verifiable"] = score(srcOK, srcTotal)
	r.Scores["checklist_items"] = score(clHit, clTotal)
	r.Scores["checklist_overall"] = score(overallHit, len(exp.Tenders))
	r.Scores["forms_complete"] = score(formsClean, len(exp.Tenders))
	r.Scores["ready_for_review"] = score(ready, len(exp.Tenders))

	var usage api.Usage
	if err := c.json(ctx, "GET", "/usage", nil, &usage); err == nil {
		r.Usage = UsageResult{UsedCents: usage.UsedCents, BudgetCents: usage.BudgetCents, Calls: len(usage.Events), Models: map[string]int{}}
		for _, e := range usage.Events {
			r.Usage.TokensIn += e.TokensIn
			r.Usage.TokensOut += e.TokensOut
			r.Usage.Models[e.Model]++
			if r.Provider == "" {
				r.Provider = e.Model
			}
			if e.TenderId != nil {
				for i := range r.Tenders {
					if r.Tenders[i].TenderID == e.TenderId.String() {
						r.Tenders[i].CostCents += e.CostCents
					}
				}
			}
		}
	}
	return r, nil
}

type genericFact struct {
	Kind        string
	Value       map[string]any
	Source      api.Source
	NeedsReview bool
}

func matchFacts(want []ExpectedFact, got []genericFact) ([]FactCheck, []ExtraFact) {
	used := make([]bool, len(got))
	out := make([]FactCheck, 0, len(want))
	for _, w := range want {
		fc := FactCheck{Expected: w}
		for i, g := range got {
			if used[i] || g.Kind != w.Kind {
				continue
			}
			if ok, _ := matchAll(w.Match, g.Value); ok {
				used[i] = true
				fc.Found, fc.Got, fc.Page, fc.Quote, fc.NeedsReview = true, g.Value, g.Source.Page, g.Source.Quote, g.NeedsReview
				break
			}
		}
		out = append(out, fc)
	}

	for i := range out {
		if out[i].Found {
			continue
		}
		best, bestDiff := -1, []string(nil)
		for j, g := range got {
			if used[j] || g.Kind != out[i].Expected.Kind {
				continue
			}
			_, diff := matchAll(out[i].Expected.Match, g.Value)
			if best < 0 || len(diff) < len(bestDiff) {
				best, bestDiff = j, diff
			}
		}
		if best >= 0 {
			sort.Strings(bestDiff)
			out[i].Got, out[i].Diff, out[i].Page, out[i].Quote = got[best].Value, bestDiff, got[best].Source.Page, got[best].Source.Quote
		}
	}
	var extra []ExtraFact
	for i, g := range got {
		if !used[i] {
			extra = append(extra, ExtraFact{Kind: g.Kind, Value: g.Value, Page: g.Source.Page, Quote: g.Source.Quote})
		}
	}
	return out, extra
}

func checklistKey(it api.ChecklistItem) string {
	key := string(it.Type)
	if it.Label.Params != nil {
		for _, p := range []string{"type", "form"} {
			if v, ok := (*it.Label.Params)[p].(string); ok {
				key += ":" + v
			}
		}
	}
	return key
}

func keyMatches(want, have string) bool {
	wt, wp, _ := strings.Cut(want, ":")
	ht, hp, _ := strings.Cut(have, ":")
	if wt != ht {
		return false
	}
	if wp == "" {
		return hp == ""
	}
	return looseContains(hp, wp)
}

type pageCache struct {
	c     client
	cache map[string]string
}

func (p pageCache) contains(ctx context.Context, docPath string, page int, quote string) bool {
	key := fmt.Sprintf("%s/pages/%d", docPath, page)
	text, ok := p.cache[key]
	if !ok {
		var dp api.DocumentPage
		if err := p.c.json(ctx, "GET", key, nil, &dp); err == nil {
			text = dp.Text
		}
		p.cache[key] = text
	}
	q := norm(quote)
	return q != "" && strings.Contains(norm(text), q)
}

func waitLibrary(ctx context.Context, c client, n int, timeout time.Duration) ([]api.LibraryDocument, error) {
	deadline := time.Now().Add(timeout)
	for {
		var docs []api.LibraryDocument
		if err := c.json(ctx, "GET", "/documents", nil, &docs); err != nil {
			return nil, err
		}
		var lib []api.LibraryDocument
		pending := 0
		for _, d := range docs {
			if d.TenderId != nil {
				continue
			}
			lib = append(lib, d)
			if d.Analysis == "queued" || d.Analysis == "running" {
				pending++
			}
		}
		if len(lib) >= n && pending == 0 {
			return lib, nil
		}
		if time.Now().After(deadline) {
			return lib, fmt.Errorf("library: %d documents still being analysed after %s", pending, timeout)
		}
		select {
		case <-ctx.Done():
			return lib, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func waitTender(ctx context.Context, c client, id string, timeout time.Duration) (api.TenderDetail, error) {
	deadline := time.Now().Add(timeout)
	for {
		var d api.TenderDetail
		if err := c.json(ctx, "GET", "/tenders/"+id, nil, &d); err != nil {
			return d, err
		}
		if d.Job.State == "done" || d.Job.State == "failed" {
			return d, nil
		}
		if time.Now().After(deadline) {
			return d, fmt.Errorf("analysis still %s after %s", d.Job.State, timeout)
		}
		select {
		case <-ctx.Done():
			return d, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func docxContains(b []byte, s string) bool {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return false
	}
	for _, f := range zr.File {
		if f.Name != "word/document.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return false
		}
		defer rc.Close()
		x, _ := io.ReadAll(rc)
		return bytes.Contains(x, []byte(s))
	}
	return false
}

type referenzlisteWant = *struct {
	Contains []string `json:"contains"`
	Excludes []string `json:"excludes"`
	Why      string   `json:"why"`
}

func checkForms(ctx context.Context, c client, tr *TenderResult, tenderID string, exp Expected, ref referenzlisteWant, comp CompanyFile) {
	allowed := len(exp.Forms.MissingFieldsWithoutTyping)
	for _, f := range tr.Forms {
		if f.Prefilled != nil {
			tr.Prefilled += len(*f.Prefilled)
		}
		if f.Requested && len(f.MissingFields) > allowed {
			tr.FormProblems = append(tr.FormProblems, fmt.Sprintf("%s: empty fields %s", f.Kind, strings.Join(f.MissingFields, ", ")))
		}
	}
	if _, b, err := c.do(ctx, "GET", "/tenders/"+tenderID+"/forms/eigenerklaerung", nil, "", nil); err == nil {
		tr.FormsHaveName = docxContains(b, comp.Company.Name) && comp.Company.VatId != nil && docxContains(b, *comp.Company.VatId)
		for _, want := range exp.Forms.EigenerklaerungMustContain {
			if !docxContains(b, want) {
				tr.FormProblems = append(tr.FormProblems, fmt.Sprintf("eigenerklaerung: %q not in the DOCX", want))
			}
		}
	} else {
		tr.FormProblems = append(tr.FormProblems, "eigenerklaerung: "+err.Error())
	}
	requested := false
	for _, f := range tr.Forms {
		requested = requested || f.Kind == "referenzliste" && f.Requested
	}
	if ref != nil && requested {
		if _, b, err := c.do(ctx, "GET", "/tenders/"+tenderID+"/forms/referenzliste", nil, "", nil); err == nil {
			for _, want := range ref.Contains {
				if !docxContains(b, want) {
					tr.FormProblems = append(tr.FormProblems, fmt.Sprintf("referenzliste: %q missing", want))
				}
			}
			for _, bad := range ref.Excludes {
				if docxContains(b, bad) {
					tr.FormProblems = append(tr.FormProblems, fmt.Sprintf("referenzliste: %q listed but does not fit", bad))
				}
			}
		} else {
			tr.FormProblems = append(tr.FormProblems, "referenzliste: "+err.Error())
		}
	}
	tr.FormsComplete = len(tr.FormProblems) == 0
}

func reviewLeft(d api.TenderDetail, cl api.Checklist, prefilled int) []string {
	var out []string
	unsure := 0
	for _, f := range d.Facts {
		if f.NeedsReview && !f.Confirmed {
			unsure++
		}
	}
	if unsure > 0 {
		out = append(out, fmt.Sprintf("%d unsure tender facts to confirm", unsure))
	}
	pairs := 0
	for _, it := range cl.Items {
		if it.Status == "unclear" {
			out = append(out, "unclear requirement: "+checklistKey(it))
		}
		if it.Candidates != nil {
			for _, cd := range *it.Candidates {
				if cd.Verdict == "needs_review" {
					pairs++
				}
			}
		}
	}
	if pairs > 0 {
		out = append(out, fmt.Sprintf("%d document/requirement pairs the matcher could not settle", pairs))
	}
	if prefilled > 0 {
		out = append(out, fmt.Sprintf("%d form fields filled from documents to glance over", prefilled))
	}
	return out
}

func candidateLines(it api.ChecklistItem) []string {
	if it.Candidates == nil {
		return nil
	}
	var out []string
	for _, c := range *it.Candidates {
		label := c.Evidence.Label
		if c.Evidence.Source != nil {
			label = c.Evidence.Source.Filename
		}
		reason := c.Reason.Key
		if c.Reason.Params != nil {
			reason += " " + compact(*c.Reason.Params)
		}
		out = append(out, fmt.Sprintf("%s → %s by %s (%s)", label, c.Verdict, c.DecidedBy, reason))
	}
	return out
}
