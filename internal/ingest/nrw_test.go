package ingest

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// testdata/nrw holds unmodified files from the vergabe.NRW open-data exports of 2026-12-16
// (Datenlizenz Deutschland – Zero – Version 2.0).

var testNow = time.Date(2026, 12, 10, 12, 0, 0, 0, berlin)

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "nrw", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseNATCall(t *testing.T) {
	n, err := parseNRWNotice(readTestdata(t, "CXS7YYRDYMAAUQ1S.xml"), "CXS7YYRDYMAAUQ1S", "www.evergabe.nrw.de")
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 22, 10, 0, 0, 0, berlin)
	if n.Format != "nat" || n.Title != "Boten- und Kurierfahrten für die Bezirksregierung Düsseldorf" ||
		n.Buyer != "Bezirksregierung Düsseldorf" || n.Place != "Düsseldorf" || n.NUTS != "DEA" ||
		n.Procedure != "procedure.public" || n.DeadlineAt == nil || !n.DeadlineAt.Equal(want) ||
		!slices.Equal(n.CPV, []string{"64100000", "64120000"}) ||
		n.PortalURL != "https://www.evergabe.nrw.de/VMPSatellite/notice/CXS7YYRDYMAAUQ1S" ||
		n.DocumentsURL != "https://www.evergabe.nrw.de/VMPSatellite/notice/CXS7YYRDYMAAUQ1S/documents" {
		t.Fatalf("unexpected: %+v", withoutXML(n))
	}
	if n.PublishedAt != nil {
		t.Fatalf("NOTICE_NAT has no publication date, got %v", n.PublishedAt)
	}
	if !bytes.Contains([]byte(n.Description), []byte("Kurier- und Postfahrten")) {
		t.Fatalf("description: %q", n.Description)
	}
}

func TestParseEFormsOpen(t *testing.T) {
	n, err := parseNRWNotice(readTestdata(t, "CXPNY56DWA8.xml"), "CXPNY56DWA8", "www.evergabe.nrw.de")
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2027, 1, 6, 11, 0, 0, 0, berlin)
	if n.Format != "eforms" || n.NoticeType != "cn-standard" || n.Title != "Gefriertrocknungsanlage" ||
		n.Buyer != "Universität Siegen" || n.Place != "Siegen" || n.NUTS != "DEA5A" || n.Procedure != "procedure.open" ||
		n.DeadlineAt == nil || !n.DeadlineAt.Equal(want) || !slices.Equal(n.CPV, []string{"38000000"}) ||
		n.PortalURL != "https://www.evergabe.nrw.de/VMPSatellite/notice/CXPNY56DWA8" || n.Version != 1 ||
		n.PublishedAt == nil || n.PublishedAt.Format("2006-01-02") != "2026-12-16" {
		t.Fatalf("unexpected: %+v", withoutXML(n))
	}
}

func TestParseEFormsTwoStage(t *testing.T) {
	n, err := parseNRWNotice(readTestdata(t, "CXQ1YD8Y1M6.xml"), "CXQ1YD8Y1M6", "www.vergaben-wirtschaftsregion-aachen.de")
	if err != nil {
		t.Fatal(err)
	}

	want := time.Date(2026, 12, 17, 12, 0, 0, 0, berlin)
	if n.Procedure != "procedure.negotiated" || n.Buyer != "Kreis Düren" || n.NUTS != "DEA26" || n.Place != "Düren" ||
		n.Title != "Bevölkerungsschutzzentrum Kreis Düren - Planungsleistungen" ||
		n.DeadlineAt == nil || !n.DeadlineAt.Equal(want) || !slices.Contains(n.CPV, "71321000") {
		t.Fatalf("unexpected: %+v", withoutXML(n))
	}
}

func TestParseSkipsNonCalls(t *testing.T) {
	for _, f := range []string{
		"CXPNY03D220.xml",
		"CXPNY03DW5R.xml",
		"CXPSYDKD4YB.xml",
	} {
		_, err := parseNRWNotice(readTestdata(t, f), f[:len(f)-4], "www.evergabe.nrw.de")
		var nc errNotACall
		if !errors.As(err, &nc) {
			t.Errorf("%s: want errNotACall, got %v", f, err)
		}
	}
	if _, err := parseNRWNotice([]byte("<html><body>Wartung</body>"), "X", "h"); err == nil {
		t.Error("html page must not parse as a notice")
	}
	if _, err := parseNRWNotice([]byte("<NOTICE_NAT><PROCEDURE"), "X", "h"); err == nil {
		t.Error("truncated xml must fail")
	}
}

func TestEFormsDateTime(t *testing.T) {
	cases := []struct {
		date, clock, want string
		ok                bool
	}{
		{"2027-01-06+01:00", "11:00:00+01:00", "2027-01-06T11:00:00+01:00", true},
		{"2027-07-06+02:00", "09:30:00+02:00", "2027-07-06T09:30:00+02:00", true},
		{"2027-01-06Z", "10:00:00Z", "2027-01-06T10:00:00Z", true},
		{"2027-01-06", "", "2027-01-06T23:59:59+01:00", true},
		{"2027-01-06+01:00", "", "2027-01-06T23:59:59+01:00", true},
		{"", "10:00:00", "", false},
		{"06.01.2027", "", "", false},
	}
	for _, c := range cases {
		got, ok := eformsDateTime(c.date, c.clock)
		if ok != c.ok || (ok && !got.Equal(mustTime(t, c.want))) {
			t.Errorf("%q %q: got %v %v, want %v %v", c.date, c.clock, got, ok, c.want, c.ok)
		}
	}
}

func TestNATProcedure(t *testing.T) {
	cases := map[[2]string]string{
		{"Öffentliche Ausschreibung", "VOB"}:                                 "procedure.public_vob",
		{"Öffentliche Ausschreibung", "UVGO"}:                                "procedure.public",
		{"Beschränkte Ausschreibung mit Teilnahmewettbewerb", "VOB"}:         "procedure.limited_vob",
		{"Beschränkte Ausschreibung mit Teilnahmewettbewerb", "UVGO"}:        "procedure.limited",
		{"Verhandlungsvergabe mit öffentlichem Teilnahmewettbewerb", "UVGO"}: "procedure.negotiated",
		{"Offenes Verfahren", "VGV"}:                                         "procedure.open",
		{"Nichtoffenes Verfahren mit Teilnahmewettbewerb", "VGV"}:            "procedure.restricted",
		{"Dynamisches Beschaffungssystem", "VGV"}:                            "procedure.other",
	}
	for in, want := range cases {
		if got := natProcedure(in[0], in[1]); got != want {
			t.Errorf("%v: got %s, want %s", in, got, want)
		}
	}
}

func TestEurCents(t *testing.T) {
	if eurCents("1.00") != nil || eurCents("") != nil || eurCents("abc") != nil {
		t.Fatal("placeholders and garbage must be ignored")
	}
	if v := eurCents("500510.00"); v == nil || *v != 50051000 {
		t.Fatalf("got %v", v)
	}
}

func exportZip(t *testing.T, files ...string) []byte {
	t.Helper()
	m := map[string][]byte{}
	for _, f := range files {
		m[f] = readTestdata(t, f)
	}
	return zipOf(t, m)
}

func zipOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("index.xml")
	_, _ = w.Write([]byte(`<?xml version="1.0"?><NOTICES COUNT="0"/>`))
	for name, b := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(b)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

var allTestFiles = []string{"CXS7YYRDYMAAUQ1S.xml", "CXPNY56DWA8.xml", "CXQ1YD8Y1M6.xml", "CXPNY03D220.xml",
	"CXPNY03DW5R.xml", "CXPSYDKD4YB.xml"}

func testAdapter(srv *httptest.Server, now time.Time, paths ...string) VergabeNRW {
	v := VergabeNRW{Client: srv.Client(), Attempts: 3, Backoff: time.Millisecond, Now: func() time.Time { return now }}
	for _, p := range paths {
		v.Sources = append(v.Sources, NRWSource{Name: p, URL: srv.URL + p})
	}
	return v
}

func TestFetchFiltersAndNormalizes(t *testing.T) {
	body := exportZip(t, allTestFiles...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	v := testAdapter(srv, testNow, "/a")
	raws, st := v.FetchSource(context.Background(), v.Sources[0])
	if st.Err != nil || st.Files != 6 || st.Kept != 3 || st.NotCall != 3 || st.Broken != 0 || st.Expired != 0 {
		t.Fatalf("stats: %+v", st)
	}

	late := testAdapter(srv, time.Date(2026, 12, 18, 0, 0, 0, 0, berlin), "/a")
	_, st = late.FetchSource(context.Background(), late.Sources[0])
	if st.Kept != 2 || st.Expired != 1 {
		t.Fatalf("expired filter: %+v", st)
	}

	ids := map[string]Notice{}
	for _, r := range raws {
		n, err := v.Normalize(r, testNow)
		if err != nil {
			t.Fatal(err)
		}
		ids[n.SourceID] = n
	}
	nat := ids["CXS7YYRDYMAAUQ1S"]
	if nat.Source != "vergabe.nrw" || !nat.PublishedAt.Equal(testNow) || nat.Version != 1 || len(nat.Raw) == 0 {
		t.Fatalf("NAT notice: %+v", nat)
	}
	ef := ids["CXPNY56DWA8"]
	if ef.PublishedAt.Format("2006-01-02") != "2026-12-16" || ef.NUTS != "DEA5A" {
		t.Fatalf("eForms notice: %+v", ef)
	}
}

func TestFetchRetriesAndPartialFailure(t *testing.T) {
	body := exportZip(t, "CXS7YYRDYMAAUQ1S.xml")
	var flaky, html, down atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/flaky", func(w http.ResponseWriter, r *http.Request) {
		if flaky.Add(1) < 3 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/html", func(w http.ResponseWriter, r *http.Request) {
		if html.Add(1) < 2 {
			_, _ = w.Write([]byte("<html>Wartungsarbeiten</html>"))
			return
		}
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		down.Add(1)
		http.Error(w, "gone", http.StatusNotFound)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	ctx := context.Background()

	v := testAdapter(srv, testNow, "/flaky", "/html", "/down")
	raws, err := v.Fetch(ctx, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	if len(raws) != 1 || flaky.Load() != 3 || html.Load() != 2 {
		t.Fatalf("raws=%d flaky=%d html=%d", len(raws), flaky.Load(), html.Load())
	}
	if down.Load() != 1 {
		t.Fatalf("404 must not be retried, got %d calls", down.Load())
	}

	allDown := testAdapter(srv, testNow, "/down", "/missing")
	if _, err := allDown.Fetch(ctx, time.Time{}); err == nil {
		t.Fatal("want error when every marketplace fails")
	}

	slow := testAdapter(srv, testNow, "/flaky")
	slow.Backoff = time.Hour
	flaky.Store(0)
	cctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := slow.Fetch(cctx, time.Time{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline exceeded, got %v", err)
	}
}

func TestFetchRejectsBadExports(t *testing.T) {
	empty := exportZip(t)
	big := bytes.Repeat([]byte("PK"), 600)
	mux := http.NewServeMux()
	mux.HandleFunc("/empty", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(empty) })
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(big) })
	mux.HandleFunc("/corrupt", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("PK\x03\x04garbage")) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	v := testAdapter(srv, testNow, "/empty", "/big", "/corrupt")
	v.MaxBytes = 1000
	for _, s := range v.Sources {
		if _, st := v.FetchSource(context.Background(), s); st.Err == nil {
			t.Errorf("%s: want error", s.Name)
		}
	}
}

func withoutXML(n nrwNotice) nrwNotice { n.XML = ""; return n }

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestFetchMinInterval(t *testing.T) {
	body := exportZip(t, "CXS7YYRDYMAAUQ1S.xml")
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	now := testNow
	v := NewVergabeNRW(6 * time.Hour)
	v.Client, v.Backoff, v.Now = srv.Client(), time.Millisecond, func() time.Time { return now }
	v.Sources = []NRWSource{{Name: "a", URL: srv.URL + "/a"}}
	for i, want := range []int{1, 0} {
		raws, err := v.Fetch(context.Background(), time.Time{})
		if err != nil || len(raws) != want {
			t.Fatalf("run %d: %d notices, %v", i, len(raws), err)
		}
	}
	now = now.Add(7 * time.Hour)
	if raws, _ := v.Fetch(context.Background(), time.Time{}); len(raws) != 1 || calls.Load() != 2 {
		t.Fatalf("after interval: %d notices, %d calls", len(raws), calls.Load())
	}
}
