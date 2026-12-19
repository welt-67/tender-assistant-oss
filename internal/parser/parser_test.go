package parser

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/welt-67/tender-assistant/internal/extract"
)

func TestSupported(t *testing.T) {
	for name, want := range map[string]bool{
		"Vergabeunterlagen.pdf": true, "LV.DOCX": true, "notiz.txt": true, "README.md": true,
		"virus.exe": false, "tabelle.xlsx": false, "ohne-endung": false, "pdf": false,
	} {
		if got := Supported(name); got != want {
			t.Errorf("Supported(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestParseTextSplitsPagesAtFormFeeds(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []extract.Page
	}{
		{"single page", "Angebotsfrist: 22.01.2027", []extract.Page{{Number: 1, Text: "Angebotsfrist: 22.01.2027"}}},
		{"two pages", "Seite eins\fSeite zwei", []extract.Page{{Number: 1, Text: "Seite eins"}, {Number: 2, Text: "Seite zwei"}}},
		{"trailing form feed adds no empty page", "eins\fzwei\f\n ", []extract.Page{{Number: 1, Text: "eins"}, {Number: 2, Text: "zwei"}}},
		{"empty middle page keeps its number", "eins\f\fdrei", []extract.Page{{Number: 1, Text: "eins"}, {Number: 2, Text: ""}, {Number: 3, Text: "drei"}}},
		{"empty file is one empty page", "", []extract.Page{{Number: 1, Text: ""}}},
	}
	c := Client{SidecarURL: "http://sidecar.invalid"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := c.Parse(context.Background(), "a.TXT", []byte(tc.in))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
	if got, err := c.Parse(context.Background(), "b.md", []byte("# Titel")); err != nil || len(got) != 1 || got[0].Text != "# Titel" {
		t.Fatalf("markdown is read as text without the sidecar: %+v %v", got, err)
	}
}

func TestParseUnsupported(t *testing.T) {
	_, err := Client{}.Parse(context.Background(), "a.exe", []byte("MZ"))
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("err %v, want ErrUnsupported", err)
	}
}

func TestParseSendsPDFAndDOCXToSidecar(t *testing.T) {
	var gotName, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/parse" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		f, h, err := r.FormFile("file")
		if err != nil {
			t.Errorf("multipart field file: %v", err)
			return
		}
		b, _ := io.ReadAll(f)
		gotName, gotBody = h.Filename, string(b)
		_, _ = w.Write([]byte(`{"pages":[{"page":1,"text":"Deckblatt"},{"page":2,"text":"DIN 14675"}]}`))
	}))
	defer srv.Close()
	c := Client{SidecarURL: srv.URL}
	for _, name := range []string{"/tmp/uploads/Vergabeunterlagen.PDF", "LV.docx"} {
		pages, err := c.Parse(context.Background(), name, []byte("%PDF-1.7 bytes"))
		if err != nil {
			t.Fatal(err)
		}
		want := []extract.Page{{Number: 1, Text: "Deckblatt"}, {Number: 2, Text: "DIN 14675"}}
		if !reflect.DeepEqual(pages, want) {
			t.Fatalf("%s: pages %+v", name, pages)
		}
		if strings.Contains(gotName, "/") || gotBody != "%PDF-1.7 bytes" {
			t.Fatalf("%s: sent file %q with body %q; only the base name and the exact bytes may leave", name, gotName, gotBody)
		}
	}
}

func TestParseSidecarErrors(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{"rejected file", http.StatusUnprocessableEntity, `{"detail":"broken pdf"}`, "status 422: {\"detail\":\"broken pdf\"}"},
		{"long error body is cut", http.StatusInternalServerError, strings.Repeat("x", 500), "status 500: " + strings.Repeat("x", 200)},
		{"not JSON", http.StatusOK, "<html>", "parser sidecar:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			_, err := Client{SidecarURL: srv.URL}.Parse(context.Background(), "a.pdf", []byte("x"))
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err %v, want it to contain %q", err, tc.wantErr)
			}
			if strings.Contains(err.Error(), strings.Repeat("x", 201)) {
				t.Fatalf("error body must be cut at 200 bytes: %d bytes", len(err.Error()))
			}
		})
	}
}

func TestParseSidecarUnreachableAndCustomClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
	}))
	defer srv.Close()
	c := Client{SidecarURL: srv.URL, HTTP: &http.Client{Timeout: 20 * time.Millisecond}}
	_, err := c.Parse(context.Background(), "a.pdf", []byte("x"))
	if err == nil || !strings.HasPrefix(err.Error(), "parser sidecar: ") {
		t.Fatalf("the configured HTTP client's timeout must apply: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Client{SidecarURL: srv.URL}).Parse(ctx, "a.docx", []byte("x")); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context: %v", err)
	}
}
