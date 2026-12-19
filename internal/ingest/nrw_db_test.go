package ingest

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/welt-67/tender-assistant/internal/db"
	"github.com/welt-67/tender-assistant/internal/seed"
)

func TestNRWIngestIntoDB(t *testing.T) {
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

	var body atomic.Value
	body.Store(exportZip(t, allTestFiles...))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body.Load().([]byte))
	}))
	defer srv.Close()
	adapters := []Adapter{testAdapter(srv, testNow, "/a")}

	res, err := Run(ctx, store, adapters)
	if err != nil {
		t.Fatal(err)
	}
	if res.Fetched != 3 || res.Created != 3 {
		t.Fatalf("first run: %+v", res)
	}
	res, err = Run(ctx, store, adapters)
	if err != nil || res.Created != 0 {
		t.Fatalf("re-run: %+v %v", res, err)
	}
	var updated int
	query(t, store, `SELECT count(*) FROM notices WHERE updated_at > created_at`, &updated)
	if updated != 0 {
		t.Fatalf("unchanged notices were rewritten: %d", updated)
	}

	var firstPublished time.Time
	query(t, store, `SELECT published_at FROM notices WHERE source_id = 'CXS7YYRDYMAAUQ1S'`, &firstPublished)

	// The buyer corrects the national notice in place (no version in NOTICE_NAT).
	fixed := bytes.Replace(readTestdata(t, "CXS7YYRDYMAAUQ1S.xml"), []byte("Boten- und Kurierfahrten"), []byte("Botenfahrten"), 1)
	body.Store(zipOf(t, map[string][]byte{"CXS7YYRDYMAAUQ1S.xml": fixed, "CXPNY56DWA8.xml": readTestdata(t, "CXPNY56DWA8.xml")}))
	if res, err = Run(ctx, store, adapters); err != nil || res.Created != 0 {
		t.Fatalf("correction run: %+v %v", res, err)
	}
	var title string
	var version int
	var published time.Time
	query(t, store, `SELECT title, version, published_at FROM notices WHERE source_id = 'CXS7YYRDYMAAUQ1S'`, &title, &version, &published)
	if title != "Botenfahrten für die Bezirksregierung Düsseldorf" || version != 2 || !published.Equal(firstPublished) {
		t.Fatalf("after correction: %q v%d published %v (was %v)", title, version, published, firstPublished)
	}

	var total int
	query(t, store, `SELECT count(*) FROM notices WHERE source = 'vergabe.nrw'`, &total)
	if total != 3 {
		t.Fatalf("notices: %d", total)
	}
}

func query(t *testing.T, store *db.Store, sql string, dest ...any) {
	t.Helper()
	err := store.System(context.Background(), func(tx pgx.Tx) error { return tx.QueryRow(context.Background(), sql).Scan(dest...) })
	if err != nil {
		t.Fatal(err)
	}
}
