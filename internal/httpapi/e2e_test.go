package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/auth"
	"github.com/welt-67/tender-assistant/internal/db"
	"github.com/welt-67/tender-assistant/internal/httpapi"
	"github.com/welt-67/tender-assistant/internal/ingest"
	"github.com/welt-67/tender-assistant/internal/llm"
	"github.com/welt-67/tender-assistant/internal/parser"
	"github.com/welt-67/tender-assistant/internal/pipeline"
	"github.com/welt-67/tender-assistant/internal/seed"
	"github.com/welt-67/tender-assistant/internal/storage"
)

func TestEndToEnd(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	store, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Demo(ctx, store, "demo@example.invalid"); err != nil {
		t.Fatal(err)
	}
	files := storage.FS{Dir: t.TempDir()}
	adapters := []ingest.Adapter{ingest.Fixtures{Dir: "../../fixtures/notices"}}
	srv := httptest.NewServer((&httpapi.Server{Store: store, Auth: auth.Dev{Store: store}, Files: files,
		Adapters: adapters, AdminEnabled: true}).Handler())
	defer srv.Close()
	worker := &pipeline.Worker{Store: store, Files: files, Parser: parser.Client{SidecarURL: "http://unused.invalid"},
		Gateway: llm.NewGateway(llm.Mock{}, map[string]llm.Price{llm.MockModel: {InCents: 20, OutCents: 60}})}

	call := func(tenant, method, path string, body io.Reader, contentType string, want int, out any) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+"/api"+path, body)
		req.Header.Set("X-Dev-Tenant", tenant)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s: status %d, want %d: %s", method, path, res.StatusCode, want, b)
		}
		if out != nil {
			if err := json.Unmarshal(b, out); err != nil {
				t.Fatalf("%s %s: %v: %s", method, path, err, b)
			}
		}
	}
	jsonBody := func(v any) io.Reader { b, _ := json.Marshal(v); return bytes.NewReader(b) }

	var ing api.IngestResult
	call("demo", "POST", "/admin/ingest", nil, "", 200, &ing)
	if ing.Fetched != 10 || ing.Created != 10 {
		t.Fatalf("ingest: %+v", ing)
	}
	call("demo", "POST", "/admin/ingest", nil, "", 200, &ing)
	if ing.Created != 0 {
		t.Fatalf("re-ingest created %d", ing.Created)
	}

	var alerts []api.Alert
	call("demo", "GET", "/alerts", nil, "", 200, &alerts)
	ids := map[string]api.Alert{}
	for _, a := range alerts {
		ids[a.Notice.SourceId] = a
	}
	for _, want := range []string{"DEMO-2027-BMA-014", "DEMO-2027-RWA-007", "DEMO-2027-RWM-004"} {
		if _, ok := ids[want]; !ok {
			t.Errorf("expected alert for %s", want)
		}
	}
	for _, not := range []string{"DEMO-2027-BY-001", "DEMO-2026-BMA-099", "DEMO-2027-RG-210", "DEMO-2027-TB-055"} {
		if _, ok := ids[not]; ok {
			t.Errorf("unexpected alert for %s", not)
		}
	}
	if ids["DEMO-2027-BMA-014"].Fit != "high" {
		t.Errorf("BMA fit: %s", ids["DEMO-2027-BMA-014"].Fit)
	}

	var tender api.Tender
	call("demo", "POST", "/tenders", jsonBody(api.CreateTender{NoticeId: ids["DEMO-2027-BMA-014"].Notice.Id}), "application/json", 201, &tender)
	if tender.Analysis != "no_documents" {
		t.Fatalf("analysis %s", tender.Analysis)
	}
	doc, _ := os.ReadFile("../../fixtures/documents/DEMO-2027-BMA-014/Vergabeunterlagen.txt")
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("files", "Vergabeunterlagen.txt")
	fw.Write(doc)
	fw, _ = mw.CreateFormFile("files", "virus.exe")
	fw.Write([]byte("MZ"))
	mw.Close()
	var detail api.TenderDetail
	call("demo", "POST", "/tenders/"+tender.Id.String()+"/documents", &body, mw.FormDataContentType(), 202, &detail)
	if len(detail.Documents) != 1 || detail.Job.State != "queued" {
		t.Fatalf("upload: %+v", detail)
	}

	var agents api.AgentOverview
	call("demo", "GET", "/agents", nil, "", 200, &agents)
	if len(agents.Queue) != 1 || agents.Queue[0].Agent != api.AgentReader || agents.Queue[0].State != "queued" ||
		agents.Queue[0].TenderId == nil || *agents.Queue[0].TenderId != tender.Id || agents.Queue[0].Subject != tender.Notice.Title {
		t.Fatalf("agent queue before pipeline: %+v", agents.Queue)
	}
	if len(agents.Agents) != 6 || agents.Agents[1].Key != api.AgentReader || agents.Agents[1].Queued != 1 || agents.Agents[1].UsesModel {
		t.Fatalf("agent roster before pipeline: %+v", agents.Agents)
	}
	var otherAgents api.AgentOverview
	call("other", "GET", "/agents", nil, "", 200, &otherAgents)
	if len(otherAgents.Queue) != 0 {
		t.Fatal("agent queue leaks across tenants")
	}
	call("other", "GET", "/tenders/"+tender.Id.String(), nil, "", 404, nil)
	var otherTenders []api.Tender
	call("other", "GET", "/tenders", nil, "", 200, &otherTenders)
	if len(otherTenders) != 0 {
		t.Fatal("tenant isolation broken")
	}

	if worked, err := worker.RunOnce(ctx); err != nil || !worked {
		t.Fatalf("worker: %v %v", worked, err)
	}
	call("demo", "GET", "/tenders/"+tender.Id.String(), nil, "", 200, &detail)
	if detail.Job.State != "done" || len(detail.Facts) < 15 {
		t.Fatalf("after pipeline: state %s, %d facts, err %+v", detail.Job.State, len(detail.Facts), detail.Job.Error)
	}
	call("demo", "GET", "/agents", nil, "", 200, &agents)
	byAgent := map[api.AgentKey]api.AgentSummary{}
	for _, a := range agents.Agents {
		byAgent[a.Key] = a
	}
	if len(agents.Queue) != 0 || byAgent[api.AgentAnalyst].MonthCalls == 0 || byAgent[api.AgentAnalyst].MonthCents <= 0 ||
		byAgent[api.AgentReader].MonthCents != 0 || agents.Cost.TendersThisMonth != 1 || agents.Cost.MonthCents < byAgent[api.AgentAnalyst].MonthCents ||
		agents.Cost.TodayCents != agents.Cost.MonthCents || agents.Cost.BudgetCents <= 0 {
		t.Fatalf("agent overview after pipeline: %+v", agents)
	}
	var offer *api.Fact
	for i, f := range detail.Facts {
		if f.Kind == "deadline_offer" {
			offer = &detail.Facts[i]
		}
	}
	if offer == nil || offer.Source.Page != 1 || !strings.Contains(offer.Source.Quote, "Angebotsfrist") {
		t.Fatalf("offer deadline with source: %+v", offer)
	}
	var page api.DocumentPage
	call("demo", "GET", "/tenders/"+tender.Id.String()+"/documents/"+offer.Source.DocumentId.String()+"/pages/1", nil, "", 200, &page)
	if !strings.Contains(page.Text, offer.Source.Quote) || page.Pages != 4 {
		t.Fatalf("source page: %+v", page)
	}

	var cl api.Checklist
	call("demo", "GET", "/tenders/"+tender.Id.String()+"/checklist", nil, "", 200, &cl)
	status := map[string]api.ChecklistStatus{}
	for _, it := range cl.Items {
		key := string(it.Type)
		if it.Label.Params != nil {
			if v, ok := (*it.Label.Params)["type"]; ok {
				key += ":" + v.(string)
			}
			if v, ok := (*it.Label.Params)["form"]; ok {
				key += ":" + v.(string)
			}
		}
		status[key] = it.Status
	}
	want := map[string]api.ChecklistStatus{
		"certificate:DIN 14675": "ok", "certificate:Handwerksrolle": "ok", "reference": "missing", "insurance": "expiring",
		"turnover": "ok", "certificate:Unbedenklichkeitsbescheinigung Finanzamt": "missing", "certificate:PQ-VOB": "missing",
		"form:eigenerklaerung": "ok", "form:referenzliste": "ok",
	}
	for k, v := range want {
		if status[k] != v {
			t.Errorf("checklist %s: %s, want %s", k, status[k], v)
		}
	}
	if cl.Overall != "gaps" {
		t.Errorf("overall %s", cl.Overall)
	}

	var drafts []api.FormDraft
	call("demo", "GET", "/tenders/"+tender.Id.String()+"/forms", nil, "", 200, &drafts)
	if len(drafts) != 2 || !drafts[0].Requested || len(drafts[0].MissingFields) != 1 || drafts[0].MissingFields[0] != "vault.company.vatId" {
		t.Fatalf("forms: %+v", drafts)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/api/tenders/"+tender.Id.String()+"/forms/referenzliste", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Type"), "wordprocessingml") {
		t.Fatalf("form download: %v %v", err, res)
	}
	res.Body.Close()

	var usage api.Usage
	call("demo", "GET", "/usage", nil, "", 200, &usage)
	if len(usage.Events) != 1 || usage.Events[0].Task != "extract_facts" || usage.UsedCents <= 0 {
		t.Fatalf("usage: %+v", usage)
	}

	upload := func(tenant string, names ...string) []api.LibraryDocument {
		t.Helper()
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		for _, n := range names {
			b, err := os.ReadFile("../../fixtures/library/" + n)
			if err != nil {
				t.Fatal(err)
			}
			fw, _ := mw.CreateFormFile("files", n)
			fw.Write(b)
		}
		mw.Close()
		var out []api.LibraryDocument
		call(tenant, "POST", "/documents", &body, mw.FormDataContentType(), 202, &out)
		return out
	}
	libFiles := []string{"Versicherungsbestaetigung-Betriebshaftpflicht.txt", "Unbedenklichkeitsbescheinigung-Finanzamt.txt",
		"Referenzschreiben-Feuerwache-Nord.txt", "Angebot-BMA-Rathaus-Rheinfeld-2025.txt"}
	uploaded := upload("demo", libFiles...)
	if len(uploaded) != 4 || uploaded[0].Analysis != "queued" || uploaded[0].TenderId != nil {
		t.Fatalf("library upload: %+v", uploaded)
	}
	again := upload("demo", libFiles[0])
	if len(again) != 1 || again[0].Id != uploaded[0].Id {
		t.Fatalf("re-upload must return the existing document: %+v", again)
	}
	for range 4 {
		if worked, err := worker.RunOnce(ctx); err != nil || !worked {
			t.Fatalf("library worker: %v %v", worked, err)
		}
	}
	if worked, _ := worker.RunOnce(ctx); worked {
		t.Fatal("duplicate upload queued a second job")
	}
	var docs []api.LibraryDocument
	call("demo", "GET", "/documents", nil, "", 200, &docs)
	byName := map[string]api.LibraryDocument{}
	for _, d := range docs {
		byName[d.Filename] = d
	}
	if len(docs) != 5 || byName["Vergabeunterlagen.txt"].TenderTitle == nil {
		t.Fatalf("documents must list library and tender documents: %d", len(docs))
	}
	wantCat := map[string]api.DocumentCategory{libFiles[0]: "insurance", libFiles[1]: "certificate", libFiles[2]: "reference", libFiles[3]: "past_bid"}
	for name, cat := range wantCat {
		d := byName[name]
		if d.Category != cat || d.Analysis != "done" || len(d.Facts) == 0 {
			t.Errorf("%s: category %s, analysis %s, %d facts", name, d.Category, d.Analysis, len(d.Facts))
		}
	}
	ins := byName[libFiles[0]].Facts[0]
	if ins.Kind != "insurance" || ins.Value["coverageCents"] != float64(500000000) || ins.Value["validTo"] != "2030-12-31" {
		t.Errorf("insurance fact: %+v", ins)
	}
	call("demo", "GET", "/documents/"+ins.Source.DocumentId.String()+"/pages/1", nil, "", 200, &page)
	if !strings.Contains(page.Text, ins.Source.Quote) {
		t.Errorf("library source page: %+v", page)
	}
	var otherDocs []api.LibraryDocument
	call("other", "GET", "/documents", nil, "", 200, &otherDocs)
	if len(otherDocs) != 0 {
		t.Fatal("tenant isolation broken for documents")
	}
	call("other", "GET", "/documents/"+ins.Source.DocumentId.String()+"/pages/1", nil, "", 404, nil)

	call("demo", "GET", "/tenders/"+tender.Id.String()+"/checklist", nil, "", 200, &cl)
	for _, it := range cl.Items {
		switch it.Type {
		case "insurance":
			if it.Status != "ok" || it.Detail.Key != "detail.coverage_ok" || it.Evidence == nil || (*it.Evidence)[0].Kind != "document" ||
				(*it.Evidence)[0].Source == nil {
				t.Errorf("insurance with library evidence: %+v", it)
			}
		case "reference":
			fromLibrary, rwaRejected := false, false
			if it.Evidence != nil {
				for _, e := range *it.Evidence {
					fromLibrary = fromLibrary || e.Source != nil
				}
			}
			if it.Candidates != nil {
				for _, c := range *it.Candidates {
					rwaRejected = rwaRejected || strings.Contains(c.Evidence.Label, "Rauchabzug") && c.Verdict == "does_not_fit"
				}
			}
			if it.Status != "missing" || !fromLibrary || !rwaRejected {
				t.Errorf("fire alarm references: the library letter counts, the RWA one does not: %+v", it)
			}
		case "certificate":
			if p := *it.Label.Params; p["type"] == "Unbedenklichkeitsbescheinigung Finanzamt" && it.Status != "ok" {
				t.Errorf("tax certificate from library: %+v", it)
			}
		}
	}
	if cl.Overall != "gaps" {
		t.Errorf("overall with library: %s (two of three fire alarm references)", cl.Overall)
	}

	findAlert := func(sourceID string) api.Alert {
		t.Helper()
		call("demo", "GET", "/alerts", nil, "", 200, &alerts)
		for _, a := range alerts {
			if a.Notice.SourceId == sourceID {
				return a
			}
		}
		t.Fatalf("no alert %s", sourceID)
		return api.Alert{}
	}
	bma := findAlert("DEMO-2027-BMA-014")
	if len(bma.Scan.Similar) != 1 || bma.Scan.Similar[0].Kind != "document" || len(bma.Scan.Similar[0].Reasons) != 3 {
		t.Errorf("BMA similar bids: %+v", bma.Scan.Similar)
	}
	if len(bma.Scan.Evidence) != 1 || bma.Scan.Evidence[0].Status != "available" {
		t.Errorf("BMA evidence hints: %+v", bma.Scan.Evidence)
	}
	if fla := findAlert("DEMO-2027-FLA-031"); len(fla.Scan.Evidence) != 1 || fla.Scan.Evidence[0].Status != "missing" {
		t.Errorf("sprinkler VdS hint: %+v", fla.Scan.Evidence)
	}

	var marked api.Tender
	call("demo", "PUT", "/tenders/"+tender.Id.String()+"/status", jsonBody(map[string]string{"status": "submitted"}), "application/json", 200, &marked)
	if marked.Status != "submitted" || marked.SubmittedAt == nil {
		t.Fatalf("status: %+v", marked)
	}
	call("demo", "PUT", "/tenders/"+tender.Id.String()+"/status", jsonBody(map[string]string{"status": "maybe"}), "application/json", 400, nil)
	call("other", "PUT", "/tenders/"+tender.Id.String()+"/status", jsonBody(map[string]string{"status": "won"}), "application/json", 404, nil)
	if rwm := findAlert("DEMO-2027-RWM-004"); len(rwm.Scan.Similar) != 2 || rwm.Scan.Similar[0].Id != tender.Id {
		t.Errorf("RWM similar after submit: %+v", rwm.Scan.Similar)
	}
	var sim []api.SimilarBid
	call("demo", "GET", "/tenders/"+tender.Id.String()+"/similar", nil, "", 200, &sim)
	if len(sim) != 1 || sim[0].Kind != "document" {
		t.Errorf("similar for tender (must not list itself): %+v", sim)
	}

	ref := byName[libFiles[2]].Facts[0]
	var adopted api.AdoptResult
	call("demo", "POST", "/documents/facts/"+ref.Id.String()+"/adopt", nil, "", 201, &adopted)
	if adopted.Kind != "reference" {
		t.Fatalf("adopt: %+v", adopted)
	}
	call("demo", "POST", "/documents/facts/"+ref.Id.String()+"/adopt", nil, "", 409, nil)
	call("other", "POST", "/documents/facts/"+ins.Id.String()+"/adopt", nil, "", 404, nil)
	var refs []api.Reference
	call("demo", "GET", "/vault/references", nil, "", 200, &refs)
	if len(refs) != 4 {
		t.Errorf("vault references after adopt: %d", len(refs))
	}

	call("demo", "DELETE", "/documents/"+byName[libFiles[1]].Id.String(), nil, "", 204, nil)
	call("demo", "DELETE", "/documents/"+byName["Vergabeunterlagen.txt"].Id.String(), nil, "", 404, nil)
	call("demo", "GET", "/documents", nil, "", 200, &docs)
	if len(docs) != 4 {
		t.Errorf("documents after delete: %d", len(docs))
	}

	if err := store.System(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE tenants SET budget_cents = 0 WHERE external_id = 'demo'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	body.Reset()
	mw = multipart.NewWriter(&body)
	fw, _ = mw.CreateFormFile("files", "Nachtrag.txt")
	fw.Write([]byte("Bindefrist: 30.04.2027"))
	mw.Close()
	call("demo", "POST", "/tenders/"+tender.Id.String()+"/documents", &body, mw.FormDataContentType(), 402, nil)

	call("demo", "POST", "/alerts/"+ids["DEMO-2027-RWM-004"].Id.String()+"/feedback", jsonBody(map[string]string{"feedback": "irrelevant"}), "application/json", 204, nil)
	call("other", "POST", "/alerts/"+ids["DEMO-2027-RWM-004"].Id.String()+"/feedback", jsonBody(map[string]string{"feedback": "relevant"}), "application/json", 404, nil)

	call("demo", "POST", "/facts/"+offer.Id.String()+"/confirm", nil, "", 204, nil)
	call("other", "POST", "/facts/"+offer.Id.String()+"/confirm", nil, "", 404, nil)
	var trail []api.Signal
	call("demo", "GET", "/tenders/"+tender.Id.String()+"/signals", nil, "", 200, &trail)
	if len(trail) < 10 || trail[0].Kind != "tender.created" {
		t.Fatalf("tender trail: %d signals, first %+v", len(trail), trail)
	}
	var newer []api.Signal
	call("demo", "GET", fmt.Sprintf("/tenders/%s/signals?after=%d", tender.Id, trail[len(trail)-2].Id), nil, "", 200, &newer)
	if len(newer) != 1 || newer[0].Kind != "fact.confirmed" {
		t.Errorf("signals after cursor: %+v", newer)
	}
	call("other", "GET", "/tenders/"+tender.Id.String()+"/signals", nil, "", 404, nil)
	checkSignals(t, ctx, store, tender.Id)
}

func checkSignals(t *testing.T, ctx context.Context, store *db.Store, tenderID uuid.UUID) {
	t.Helper()
	kinds := map[string]int{}
	var tenantless, untraced int
	if err := store.System(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT kind, count(*) FROM signals GROUP BY kind`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k string
			var n int
			if err := rows.Scan(&k, &n); err != nil {
				return err
			}
			kinds[k] = n
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM signals WHERE tenant_id IS NULL AND kind <> 'ingest.source'`).Scan(&tenantless); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*) FROM signals WHERE run_id IS NULL AND actor IN ('reader', 'analyst', 'checker')`).Scan(&untraced)
	}); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"ingest.source", "alert.created", "alert.feedback", "tender.created", "doc.uploaded", "analysis.requested",
		"doc.parse", "extract.run", "llm.call", "fact.found", "checklist.evaluated", "requirement.gap", "pipeline.job",
		"similar.found", "library.adopted", "doc.deleted", "tender.status", "fact.confirmed"} {
		if kinds[k] == 0 {
			t.Errorf("no %s signal; got %v", k, kinds)
		}
	}
	if tenantless != 0 || untraced != 0 {
		t.Errorf("tenantless signals %d, pipeline signals without run %d", tenantless, untraced)
	}

	var otherSees, demoSees int
	var other, demo uuid.UUID
	if err := store.System(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT id FROM tenants WHERE external_id = 'other'`).Scan(&other); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT id FROM tenants WHERE external_id = 'demo'`).Scan(&demo)
	}); err != nil {
		t.Fatal(err)
	}
	_ = store.Tenant(ctx, other, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM signals WHERE tender_id = $1`, tenderID).Scan(&otherSees)
	})
	_ = store.Tenant(ctx, demo, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM v_extraction_runs WHERE tender_id = $1`, tenderID).Scan(&demoSees)
	})
	if otherSees != 0 || demoSees == 0 {
		t.Errorf("signal isolation: other firm sees %d, owner sees %d extraction runs", otherSees, demoSees)
	}

	err := store.Tenant(ctx, demo, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE signals SET kind = 'tampered' WHERE tender_id = $1`, tenderID)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Errorf("signals must be append-only, update gave %v", err)
	}
}
