package httpapi_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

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

type sseEvent struct {
	name string
	data map[string]any
}

func readSSE(t *testing.T, r io.Reader) []sseEvent {
	t.Helper()
	var out []sseEvent
	var name string
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			var d map[string]any
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &d); err != nil {
				t.Fatalf("sse data %q: %v", line, err)
			}
			out = append(out, sseEvent{name: name, data: d})
		}
	}
	return out
}

func find(events []sseEvent, name string) *sseEvent {
	for i := range events {
		if events[i].name == name {
			return &events[i]
		}
	}
	return nil
}

func TestChatEndToEnd(t *testing.T) {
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
	gw := llm.NewGateway(llm.Mock{}, map[string]llm.Price{llm.MockModel: {InCents: 20, OutCents: 60}})
	files := storage.FS{Dir: t.TempDir()}
	srv := httptest.NewServer((&httpapi.Server{Store: store, Auth: auth.Dev{Store: store}, Files: files,
		Adapters: []ingest.Adapter{ingest.Fixtures{Dir: "../../fixtures/notices"}}, AdminEnabled: true, Gateway: gw}).Handler())
	defer srv.Close()
	worker := &pipeline.Worker{Store: store, Files: files, Parser: parser.Client{SidecarURL: "http://unused.invalid"}, Gateway: gw}

	do := func(tenant, method, path string, body io.Reader, contentType string) *http.Response {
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
		return res
	}
	call := func(tenant, method, path string, in any, want int, out any) {
		t.Helper()
		var body io.Reader
		if in != nil {
			b, _ := json.Marshal(in)
			body = bytes.NewReader(b)
		}
		res := do(tenant, method, path, body, "application/json")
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
	stream := func(tenant, path string, in any) []sseEvent {
		t.Helper()
		b, _ := json.Marshal(in)
		res := do(tenant, "POST", path, bytes.NewReader(b), "application/json")
		defer res.Body.Close()
		if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
			raw, _ := io.ReadAll(res.Body)
			t.Fatalf("POST %s: %d %s", path, res.StatusCode, raw)
		}
		return readSSE(t, res.Body)
	}

	call("demo", "POST", "/admin/ingest", nil, 200, nil)
	var alerts []api.Alert
	call("demo", "GET", "/alerts", nil, 200, &alerts)
	var notice api.Alert
	for _, a := range alerts {
		if a.Notice.SourceId == "DEMO-2027-BMA-014" {
			notice = a
		}
	}
	var tender api.Tender
	call("demo", "POST", "/tenders", api.CreateTender{NoticeId: notice.Notice.Id}, 201, &tender)
	doc, _ := os.ReadFile("../../fixtures/documents/DEMO-2027-BMA-014/Vergabeunterlagen.txt")
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("files", "Vergabeunterlagen.txt")
	fw.Write(doc)
	mw.Close()
	do("demo", "POST", "/tenders/"+tender.Id.String()+"/documents", &body, mw.FormDataContentType()).Body.Close()
	if worked, err := worker.RunOnce(ctx); err != nil || !worked {
		t.Fatalf("worker: %v %v", worked, err)
	}

	var th api.ChatThread
	call("demo", "POST", "/chat/threads", api.ChatThreadInput{TenderId: &tender.Id}, 201, &th)
	base := "/chat/threads/" + th.Id.String()

	ev := stream("demo", base+"/messages", api.ChatMessageInput{Text: "Wo steht die Angebotsfrist?"})
	if s := find(ev, "tool_start"); s == nil || s.data["tool"] != "search_documents" {
		t.Fatalf("no document search: %+v", ev)
	}
	if e := find(ev, "tool_end"); e == nil || e.data["ok"] != true {
		t.Fatalf("search failed: %+v", ev)
	}
	if txt := find(ev, "text"); txt == nil || !strings.Contains(txt.data["text"].(string), "Angebotsfrist") {
		t.Fatalf("answer does not quote the hit: %+v", ev)
	}
	if d := find(ev, "done"); d == nil || d.data["outcome"] != "done" {
		t.Fatalf("not done: %+v", ev)
	}

	ev = stream("demo", base+"/messages", api.ChatMessageInput{Text: "Markiere als abgegeben"})
	a := find(ev, "approval")
	if a == nil || a.data["tool"] != "set_tender_status" || find(ev, "done").data["outcome"] != "needs_approval" {
		t.Fatalf("no approval asked: %+v", ev)
	}
	var detail api.ChatThreadDetail
	call("demo", "GET", base, nil, 200, &detail)
	if detail.Pending == nil || detail.Pending.Tool != "set_tender_status" || len(detail.Messages) != 3 || detail.Thread.Title != "Wo steht die Angebotsfrist?" {
		t.Fatalf("thread before approval: %+v", detail)
	}
	var tn api.Tender
	call("demo", "GET", "/tenders/"+tender.Id.String(), nil, 200, &struct{ Tender *api.Tender }{&tn})
	if tn.Status != "preparing" {
		t.Fatalf("status changed before approval: %s", tn.Status)
	}

	call("other", "GET", base, nil, 404, nil)
	res := do("other", "POST", base+"/messages", strings.NewReader(`{"text":"hallo"}`), "application/json")
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Fatalf("other tenant could post: %d", res.StatusCode)
	}

	ev = stream("demo", base+"/approvals/"+a.data["callId"].(string), api.ChatApprovalInput{Approve: true})
	if d := find(ev, "done"); d == nil || d.data["outcome"] != "done" {
		t.Fatalf("after approval: %+v", ev)
	}
	call("demo", "GET", "/tenders/"+tender.Id.String(), nil, 200, &struct{ Tender *api.Tender }{&tn})
	if tn.Status != "submitted" {
		t.Fatalf("status after approval: %s", tn.Status)
	}
	detail = api.ChatThreadDetail{}
	call("demo", "GET", base, nil, 200, &detail)
	if detail.Pending != nil {
		t.Fatalf("still pending")
	}
	call("demo", "POST", base+"/approvals/"+a.data["callId"].(string), api.ChatApprovalInput{Approve: true}, 409, nil)

	var threads []api.ChatThread
	call("demo", "GET", "/chat/threads", nil, 200, &threads)
	call("other", "GET", "/chat/threads", nil, 200, &threads)
	if len(threads) != 0 {
		t.Fatalf("other tenant sees threads")
	}
	var metered int
	err = store.System(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM usage_events WHERE task = 'chat.step'`).Scan(&metered)
	})
	if err != nil || metered < 4 {
		t.Fatalf("chat steps metered: %d %v", metered, err)
	}
	call("demo", "DELETE", base, nil, 204, nil)
	call("demo", "GET", base, nil, 404, nil)
}
