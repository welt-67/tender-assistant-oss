package httpapi_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/auth"
	"github.com/welt-67/tender-assistant/internal/connectors"
	"github.com/welt-67/tender-assistant/internal/db"
	"github.com/welt-67/tender-assistant/internal/httpapi"
	"github.com/welt-67/tender-assistant/internal/llm"
	"github.com/welt-67/tender-assistant/internal/parser"
	"github.com/welt-67/tender-assistant/internal/pipeline"
	"github.com/welt-67/tender-assistant/internal/seed"
	"github.com/welt-67/tender-assistant/internal/sources"
	"github.com/welt-67/tender-assistant/internal/storage"
)

type emptySource struct{}

func (emptySource) Check(context.Context) error                             { return nil }
func (emptySource) Walk(context.Context, func(connectors.Item) error) error { return nil }
func (emptySource) Open(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("")), nil
}
func (emptySource) Close() error { return nil }

func init() {
	connectors.Register(connectors.Plugin{Kind: "plain-test", Fields: []connectors.Field{{Key: "root", Required: true}},
		New: func(context.Context, connectors.Config) (connectors.Connector, error) { return emptySource{}, nil }})
}

func sysRow(t *testing.T, store *db.Store, dst any, query string, args ...any) {
	t.Helper()
	err := store.System(context.Background(), func(tx pgx.Tx) error { return tx.QueryRow(context.Background(), query, args...).Scan(dst) })
	if err != nil {
		t.Fatal(err)
	}
}

func TestDocumentSourceSyncsS3BucketIntoLibrary(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	store, err := db.Open(ctx, dbURL)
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

	backend := s3mem.New()
	s3srv := httptest.NewServer(gofakes3.New(backend).Server())
	defer s3srv.Close()
	if err := backend.CreateBucket("firma"); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(s3srv.URL)
	bucket, err := minio.New(u.Host, &minio.Options{Creds: credentials.NewStaticV4("AKIA", "s3-geheim", ""), Region: "us-east-1"})
	if err != nil {
		t.Fatal(err)
	}
	put := func(key, body string) {
		t.Helper()
		if _, err := bucket.PutObject(ctx, "firma", key, strings.NewReader(body), int64(len(body)), minio.PutObjectOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	fixture := func(name string) string {
		b, err := os.ReadFile("../../fixtures/library/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	put("Nachweise/Versicherung.txt", fixture("Versicherungsbestaetigung-Betriebshaftpflicht.txt"))
	put("Nachweise/Referenzen/Feuerwache.txt", fixture("Referenzschreiben-Feuerwache-Nord.txt"))
	put("Nachweise/Foto.jpg", "jpeg")
	put("Privat/Gehalt.txt", "nicht importieren")

	key := make([]byte, 32)
	_, _ = rand.Read(key)
	sealer, err := sources.NewSealer(base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatal(err)
	}
	files := storage.FS{Dir: t.TempDir()}
	svc := &sources.Service{Store: store, Blobs: files, Sealer: sealer, AllowPrivate: true}
	srv := httptest.NewServer((&httpapi.Server{Store: store, Auth: auth.Dev{Store: store}, Files: files, Sources: svc}).Handler())
	defer srv.Close()
	worker := &pipeline.Worker{Store: store, Files: files, Parser: parser.Client{SidecarURL: "http://unused.invalid"},
		Gateway: llm.NewGateway(llm.Mock{}, map[string]llm.Price{llm.MockModel: {InCents: 20, OutCents: 60}})}

	call := func(tenant, method, path string, body any, want int, out any) string {
		t.Helper()
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, srv.URL+"/api"+path, rd)
		req.Header.Set("X-Dev-Tenant", tenant)
		req.Header.Set("Content-Type", "application/json")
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
		return string(b)
	}
	sync := func() {
		t.Helper()
		if ran, err := svc.RunOnce(ctx); err != nil || !ran {
			t.Fatalf("sync: ran %v, %v", ran, err)
		}
	}
	drain := func() int {
		n := 0
		for {
			worked, err := worker.RunOnce(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !worked {
				return n
			}
			n++
		}
	}

	var plugins []api.SourcePlugin
	call("demo", "GET", "/document-sources/plugins", nil, 200, &plugins)
	kinds := map[string]bool{}
	for _, p := range plugins {
		kinds[p.Kind] = true
	}
	for _, k := range []string{"nfs", "s3", "sharepoint", "smb"} {
		if !kinds[k] {
			t.Fatalf("plugin %s missing: %+v", k, plugins)
		}
	}

	var plain api.DocumentSource
	call("demo", "POST", "/document-sources", api.NewDocumentSource{Kind: "plain-test", Name: "Ohne Geheimnis", Settings: map[string]string{"root": "x"}}, 201, &plain)
	if plain.SecretKeys == nil || len(plain.SecretKeys) != 0 {
		t.Fatalf("plugin without secret fields: %+v", plain)
	}
	call("demo", "DELETE", "/document-sources/"+plain.Id.String(), nil, 204, nil)

	settings := map[string]string{"endpoint": s3srv.URL, "region": "us-east-1", "bucket": "firma", "prefix": "Nachweise",
		"accessKeyId": "AKIA", "secretAccessKey": "s3-geheim"}
	interval := 60
	body := api.NewDocumentSource{Kind: "s3", Name: "Firmen-Bucket", Settings: settings, IntervalMinutes: &interval}

	missing := map[string]string{"endpoint": s3srv.URL, "accessKeyId": "AKIA", "secretAccessKey": "x"}
	if got := call("demo", "POST", "/document-sources", api.NewDocumentSource{Kind: "s3", Name: "x", Settings: missing}, 400, nil); !strings.Contains(got, "bucket") {
		t.Errorf("missing field: %s", got)
	}
	call("demo", "POST", "/document-sources", api.NewDocumentSource{Kind: "ftp", Name: "x", Settings: settings}, 400, nil)
	wrongBucket := map[string]string{}
	for k, v := range settings {
		wrongBucket[k] = v
	}
	wrongBucket["bucket"] = "gibtsnicht"
	call("demo", "POST", "/document-sources", api.NewDocumentSource{Kind: "s3", Name: "x", Settings: wrongBucket}, 422, nil)

	var src api.DocumentSource
	raw := call("demo", "POST", "/document-sources", body, 201, &src)
	if strings.Contains(raw, "s3-geheim") || src.Settings["secretAccessKey"] != "" || len(src.SecretKeys) != 1 || src.SecretKeys[0] != "secretAccessKey" {
		t.Fatalf("secret must not be returned: %s", raw)
	}
	if src.Status != "never" || src.Settings["bucket"] != "firma" {
		t.Fatalf("created: %+v", src)
	}
	var stored []byte
	sysRow(t, store, &stored, `SELECT secret FROM document_sources WHERE id = $1`, src.Id)
	if bytes.Contains(stored, []byte("s3-geheim")) || len(stored) == 0 {
		t.Fatal("secret must be stored encrypted")
	}

	var other []api.DocumentSource
	call("zweitfirma", "GET", "/document-sources", nil, 200, &other)
	if len(other) != 0 {
		t.Fatalf("other tenant sees sources: %+v", other)
	}
	call("zweitfirma", "POST", "/document-sources/"+src.Id.String()+"/sync", nil, 404, nil)

	sync()
	if ran, _ := svc.RunOnce(ctx); ran {
		t.Fatal("source must wait for its interval after a sync")
	}
	call("demo", "GET", "/document-sources/"+src.Id.String()+"/sync", nil, 405, nil)
	var listed []api.DocumentSource
	call("demo", "GET", "/document-sources", nil, 200, &listed)
	got := listed[0]
	if got.Status != "ok" || got.Counts.Seen != 3 || got.Counts.Imported != 2 || got.Counts.Skipped != 1 || got.Documents != 2 || got.LastSyncAt == nil {
		t.Fatalf("after first sync: %+v", got)
	}
	if n := drain(); n != 2 {
		t.Fatalf("extraction jobs: %d", n)
	}
	var docs []api.LibraryDocument
	call("demo", "GET", "/documents", nil, 200, &docs)
	byPath := map[string]api.LibraryDocument{}
	for _, d := range docs {
		if d.Origin != nil {
			byPath[d.Origin.Path] = d
		}
	}
	ins := byPath["Nachweise/Versicherung.txt"]
	if ins.Filename != "Versicherung.txt" || ins.Category != "insurance" || ins.Origin.SourceName == nil || *ins.Origin.SourceName != "Firmen-Bucket" ||
		*ins.Origin.Kind != "s3" || len(ins.Facts) == 0 {
		t.Fatalf("imported insurance: %+v", ins)
	}
	if byPath["Nachweise/Referenzen/Feuerwache.txt"].Category != "reference" {
		t.Fatalf("imported reference: %+v", byPath["Nachweise/Referenzen/Feuerwache.txt"])
	}

	put("Nachweise/Kopie/Versicherung.txt", fixture("Versicherungsbestaetigung-Betriebshaftpflicht.txt"))
	call("demo", "POST", "/document-sources/"+src.Id.String()+"/sync", nil, 202, nil)
	sync()
	call("demo", "GET", "/document-sources", nil, 200, &listed)
	if c := listed[0].Counts; c.Unchanged != 2 || c.Imported != 0 || c.Duplicates != 1 {
		t.Fatalf("unchanged files must not be imported again, a copy counts as duplicate: %+v", c)
	}
	if err := bucket.RemoveObject(ctx, "firma", "Nachweise/Kopie/Versicherung.txt", minio.RemoveObjectOptions{}); err != nil {
		t.Fatal(err)
	}
	if n := drain(); n != 0 {
		t.Fatalf("no new jobs expected: %d", n)
	}

	call("demo", "DELETE", "/documents/"+byPath["Nachweise/Referenzen/Feuerwache.txt"].Id.String(), nil, 204, nil)
	put("Nachweise/Versicherung.txt", fixture("Versicherungsbestaetigung-Betriebshaftpflicht.txt")+"\nNachtrag 2027.")
	if err := bucket.RemoveObject(ctx, "firma", "Nachweise/Foto.jpg", minio.RemoveObjectOptions{}); err != nil {
		t.Fatal(err)
	}
	call("demo", "POST", "/document-sources/"+src.Id.String()+"/sync", nil, 202, nil)
	sync()
	call("demo", "GET", "/document-sources", nil, 200, &listed)
	if c := listed[0].Counts; c.Imported != 1 || c.Unchanged != 1 || c.Seen != 2 {
		t.Fatalf("changed file re-imported, deleted document left alone: %+v", c)
	}
	var gone int
	sysRow(t, store, &gone, `SELECT count(*) FROM source_items WHERE gone_at IS NOT NULL`)
	if gone != 1 {
		t.Fatalf("only the removed copy is gone, unsupported files are not tracked: %d", gone)
	}
	if err := bucket.RemoveObject(ctx, "firma", "Nachweise/Referenzen/Feuerwache.txt", minio.RemoveObjectOptions{}); err != nil {
		t.Fatal(err)
	}
	call("demo", "POST", "/document-sources/"+src.Id.String()+"/sync", nil, 202, nil)
	sync()
	sysRow(t, store, &gone, `SELECT count(*) FROM source_items WHERE gone_at IS NOT NULL`)
	if gone != 2 {
		t.Fatalf("removed file must be marked gone: %d", gone)
	}
	drain()

	off := false
	call("demo", "PATCH", "/document-sources/"+src.Id.String(), api.DocumentSourcePatch{Enabled: &off}, 200, &got)
	if got.Enabled || got.NextSyncAt != nil {
		t.Fatalf("disabled: %+v", got)
	}
	call("demo", "POST", "/document-sources/"+src.Id.String()+"/sync", nil, 202, nil)
	if ran, _ := svc.RunOnce(ctx); ran {
		t.Fatal("disabled source must not sync")
	}

	if err := store.System(ctx, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, `UPDATE tenants SET budget_cents = 0`); return err }); err != nil {
		t.Fatal(err)
	}
	on := true
	call("demo", "PATCH", "/document-sources/"+src.Id.String(), api.DocumentSourcePatch{Enabled: &on}, 200, nil)
	put("Nachweise/Neu.txt", fixture("Unbedenklichkeitsbescheinigung-Finanzamt.txt"))
	call("demo", "POST", "/document-sources/"+src.Id.String()+"/sync", nil, 202, nil)
	sync()
	call("demo", "GET", "/document-sources", nil, 200, &listed)
	if listed[0].Status != "budget" || listed[0].Counts.Imported != 0 {
		t.Fatalf("budget used up must stop the import: %+v", listed[0])
	}

	call("demo", "DELETE", "/document-sources/"+src.Id.String(), nil, 204, nil)
	var after []api.LibraryDocument
	call("demo", "GET", "/documents", nil, 200, &after)
	kept := 0
	for _, d := range after {
		if d.Filename == "Versicherung.txt" {
			kept++
			if d.Origin != nil {
				t.Errorf("origin must be cleared with the source: %+v", d.Origin)
			}
		}
	}
	if kept != 2 {
		t.Fatalf("imported documents stay after disconnecting: %d", kept)
	}
	var signals int
	sysRow(t, store, &signals, `SELECT count(*) FROM signals WHERE kind IN ('source.connected', 'source.sync', 'source.disconnected')`)
	if signals < 6 {
		t.Fatalf("source signals: %d", signals)
	}
}
