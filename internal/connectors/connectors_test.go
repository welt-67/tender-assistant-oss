package connectors

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func collect(t *testing.T, c Connector) map[string]Item {
	t.Helper()
	out := map[string]Item{}
	if err := c.Walk(context.Background(), func(it Item) error { out[it.Path] = it; return nil }); err != nil {
		t.Fatalf("walk: %v", err)
	}
	return out
}

func read(t *testing.T, c Connector, p string) string {
	t.Helper()
	rc, err := c.Open(context.Background(), p)
	if err != nil {
		t.Fatalf("open %s: %v", p, err)
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(b)
}

func keys(m map[string]Item) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestRegistryHasAllPlugins(t *testing.T) {
	var kinds []string
	for _, p := range Plugins() {
		kinds = append(kinds, p.Kind)
	}
	if strings.Join(kinds, ",") != "nfs,s3,sharepoint,smb" {
		t.Fatalf("plugins: %v", kinds)
	}
	_, err := Validate("s3", Config{Settings: map[string]string{"endpoint": "x"}})
	var missing MissingFieldError
	if !errors.As(err, &missing) || missing.Field != "bucket" {
		t.Fatalf("missing field: %v", err)
	}
	if _, err := Validate("ftp", Config{}); !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("unknown kind: %v", err)
	}
}

func TestSplitKeepsSecretsApartAndDropsUnknown(t *testing.T) {
	p, _ := Lookup("smb")
	plain, secret := Split(map[string]string{"host": " nas ", "password": " pw ", "evil": "x"}, p.Fields)
	if plain["host"] != "nas" || secret["password"] != " pw " || len(plain)+len(secret) != 2 {
		t.Fatalf("split: %v %v", plain, secret)
	}
}

func TestPrivateAddressesRefusedByDefault(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if _, err := dial(context.Background(), false, ln.Addr().String()); !errors.Is(err, ErrPrivateAddress) {
		t.Fatalf("loopback must be refused: %v", err)
	}
	conn, err := dial(context.Background(), true, ln.Addr().String())
	if err != nil {
		t.Fatalf("allowed: %v", err)
	}
	conn.Close()
	for _, ip := range []string{"10.1.2.3", "192.168.0.1", "169.254.169.254", "100.64.0.1", "::1", "fd00::1"} {
		if err := publicOnly("tcp", net.JoinHostPort(ip, "445"), nil); !errors.Is(err, ErrPrivateAddress) {
			t.Errorf("%s: %v", ip, err)
		}
	}
	if err := publicOnly("tcp", "52.1.2.3:443", nil); err != nil {
		t.Errorf("public: %v", err)
	}
}

func TestHTTPClientDoesNotDependOnDefaultTransportType(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("wrapped") })
	defer func() { http.DefaultTransport = old }()
	if httpClient(false) == nil {
		t.Fatal("no client")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestS3WalksPrefixAndReads(t *testing.T) {
	backend := s3mem.New()
	srv := httptest.NewServer(gofakes3.New(backend).Server())
	defer srv.Close()
	if err := backend.CreateBucket("firma"); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(srv.URL)
	admin, err := minio.New(u.Host, &minio.Options{Creds: credentials.NewStaticV4("k", "s", ""), Region: "us-east-1"})
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"Nachweise/haftpflicht.pdf": "pdf", "Nachweise/Referenzen/schule.docx": "docx", "Privat/x.txt": "no"} {
		if _, err := admin.PutObject(context.Background(), "firma", k, bytes.NewReader([]byte(v)), int64(len(v)), minio.PutObjectOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	cfg := Config{Settings: map[string]string{"endpoint": srv.URL, "bucket": "firma", "prefix": "/Nachweise/", "accessKeyId": "k", "region": "us-east-1"},
		Secrets: map[string]string{"secretAccessKey": "s"}, AllowPrivate: true}
	c, err := Open(context.Background(), "s3", cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	items := collect(t, c)
	if got := strings.Join(keys(items), ","); got != "Nachweise/Referenzen/schule.docx,Nachweise/haftpflicht.pdf" {
		t.Fatalf("items: %s", got)
	}
	if items["Nachweise/haftpflicht.pdf"].Version == "" || items["Nachweise/haftpflicht.pdf"].Size != 3 {
		t.Fatalf("item: %+v", items["Nachweise/haftpflicht.pdf"])
	}
	if got := read(t, c, "Nachweise/haftpflicht.pdf"); got != "pdf" {
		t.Fatalf("read: %q", got)
	}
}

func TestS3RefusesPlainHTTPAndPrivateHostsInProduction(t *testing.T) {
	cfg := Config{Settings: map[string]string{"endpoint": "http://minio:9000", "bucket": "bkt", "accessKeyId": "k"}, Secrets: map[string]string{"secretAccessKey": "s"}}
	if _, err := Open(context.Background(), "s3", cfg); err == nil {
		t.Fatal("http endpoint must be refused")
	}
	cfg.Settings["endpoint"] = "https://127.0.0.1:1"
	c, err := Open(context.Background(), "s3", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "private") {
		t.Fatalf("loopback endpoint must be refused: %v", err)
	}
}

type fakeGraph struct {
	files map[string]string
	token string
}

func (g *fakeGraph) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.EscapedPath()
	if strings.HasSuffix(path, "/oauth2/v2.0/token") {
		_ = r.ParseForm()
		if r.Form.Get("client_secret") != "geheim" || !strings.Contains(path, "/tid/") {
			http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"` + g.token + `","token_type":"Bearer","expires_in":3600}`))
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+g.token {
		http.Error(w, `{"error":{"code":"unauthenticated"}}`, http.StatusUnauthorized)
		return
	}
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	folder := map[string]any{}
	switch {
	case path == "/v1.0/sites/firma.sharepoint.com:/sites/Bau":
		reply(map[string]any{"id": "site1"})
	case path == "/v1.0/sites/site1/drives":
		reply(map[string]any{"value": []any{map[string]any{"id": "d-other", "name": "Andere"}, map[string]any{"id": "drive1", "name": "Dokumente"}}})
	case path == "/v1.0/drives/drive1/root:/Nachweise:":
		reply(map[string]any{"id": "f-root", "name": "Nachweise", "folder": folder})
	case path == "/v1.0/drives/drive1/items/f-root/children" && r.URL.Query().Get("page") == "":
		reply(map[string]any{
			"value":           []any{map[string]any{"id": "i1", "name": "Haftpflicht 2026.pdf", "size": 3, "cTag": "c1", "file": map[string]any{}}},
			"@odata.nextLink": "http://" + r.Host + "/v1.0/drives/drive1/items/f-root/children?page=2",
		})
	case path == "/v1.0/drives/drive1/items/f-root/children":
		reply(map[string]any{"value": []any{map[string]any{"id": "f-ref", "name": "Referenzen", "folder": folder}}})
	case path == "/v1.0/drives/drive1/items/f-ref/children":
		reply(map[string]any{"value": []any{map[string]any{"id": "i2", "name": "Schule.docx", "size": 4, "eTag": "e2", "file": map[string]any{}}}})
	case strings.HasSuffix(path, ":/content"):
		name := strings.TrimSuffix(strings.TrimPrefix(path, "/v1.0/drives/drive1/root:/"), ":/content")
		body, ok := g.files[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	default:
		http.Error(w, `{"error":{"code":"itemNotFound","message":"`+path+`"}}`, http.StatusNotFound)
	}
}

func TestSharePointWalksLibraryFolderWithPagingAndReads(t *testing.T) {
	g := &fakeGraph{token: "tok", files: map[string]string{"Nachweise/Haftpflicht%202026.pdf": "pdf", "Nachweise/Referenzen/Schule.docx": "docx"}}
	srv := httptest.NewServer(g)
	defer srv.Close()
	oldGraph, oldLogin := graphBase, loginBase
	graphBase, loginBase = srv.URL+"/v1.0", srv.URL
	defer func() { graphBase, loginBase = oldGraph, oldLogin }()

	cfg := Config{Settings: map[string]string{"siteUrl": "https://firma.sharepoint.com/sites/Bau/", "library": "dokumente", "folder": "Nachweise",
		"tenantId": "tid", "clientId": "app"}, Secrets: map[string]string{"clientSecret": "geheim"}, AllowPrivate: true}
	c, err := Open(context.Background(), "sharepoint", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	items := collect(t, c)
	if got := strings.Join(keys(items), ","); got != "Haftpflicht 2026.pdf,Referenzen/Schule.docx" {
		t.Fatalf("items: %s", got)
	}
	if items["Haftpflicht 2026.pdf"].Version != "c1" || items["Referenzen/Schule.docx"].Version != "e2" {
		t.Fatalf("versions: %+v", items)
	}
	if got := read(t, c, "Haftpflicht 2026.pdf"); got != "pdf" {
		t.Fatalf("read: %q", got)
	}

	cfg.Secrets["clientSecret"] = "falsch"
	if _, err := Open(context.Background(), "sharepoint", cfg); err == nil {
		t.Fatal("wrong secret must fail")
	}
	cfg.Secrets["clientSecret"] = "geheim"
	cfg.Settings["library"] = "Fehlt"
	if _, err := Open(context.Background(), "sharepoint", cfg); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing library: %v", err)
	}
}

func TestSharePointOnlyTalksToSharePointHosts(t *testing.T) {
	cfg := Config{Settings: map[string]string{"siteUrl": "https://intranet.example.com/sites/x", "tenantId": "t", "clientId": "c"},
		Secrets: map[string]string{"clientSecret": "s"}}
	if _, err := Open(context.Background(), "sharepoint", cfg); err == nil || !strings.Contains(err.Error(), "sharepoint.com") {
		t.Fatalf("foreign host: %v", err)
	}
}

func TestSMBAgainstRealServer(t *testing.T) {
	addr := os.Getenv("SMB_TEST_ADDR")
	if addr == "" {
		t.Skip("SMB_TEST_ADDR not set (host:port of a samba share \"docs\" with user tender / tender and files under Nachweise/, see make up-sources)")
	}
	host, port, _ := net.SplitHostPort(addr)
	cfg := Config{Settings: map[string]string{"host": host, "port": port, "share": "docs", "folder": "Nachweise", "username": "tender"},
		Secrets: map[string]string{"password": "tender"}, AllowPrivate: true}
	c, err := Open(context.Background(), "smb", cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	items := collect(t, c)
	if len(items) == 0 {
		t.Fatal("no files under Nachweise/")
	}
	nested := false
	for p, it := range items {
		nested = nested || strings.Contains(p, "/")
		if it.Version == "" || strings.HasPrefix(p, "Nachweise") {
			t.Errorf("item %s: %+v", p, it)
		}
		if got := read(t, c, p); int64(len(got)) != it.Size {
			t.Errorf("%s: read %d bytes, listed %d", p, len(got), it.Size)
		}
	}
	if os.Getenv("SMB_TEST_NESTED") != "" && !nested {
		t.Errorf("subfolders not walked: %v", keys(items))
	}
	cfg.Secrets["password"] = "falsch"
	if _, err := Open(context.Background(), "smb", cfg); err == nil {
		t.Fatal("wrong password must fail")
	}
	cfg.AllowPrivate = false
	cfg.Secrets["password"] = "tender"
	if _, err := Open(context.Background(), "smb", cfg); !errors.Is(err, ErrPrivateAddress) {
		t.Fatalf("private host must be refused: %v", err)
	}
}

func TestNFSAgainstRealServer(t *testing.T) {
	addr := os.Getenv("NFS_TEST_ADDR")
	if addr == "" {
		t.Skip("NFS_TEST_ADDR not set (host:port of an NFSv4 server exporting /docs with files under Nachweise/, see make up-sources)")
	}
	host, port, _ := net.SplitHostPort(addr)
	cfg := Config{Settings: map[string]string{"host": host, "port": port, "export": "/docs", "folder": "Nachweise"}, AllowPrivate: true}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := Open(ctx, "nfs", cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Check(ctx); err != nil {
		t.Fatalf("check: %v", err)
	}
	items := collect(t, c)
	if len(items) == 0 {
		t.Fatal("no files under Nachweise/")
	}
	nested := false
	for p, it := range items {
		nested = nested || strings.Contains(p, "/")
		if it.Version == "" || strings.HasPrefix(p, "/") {
			t.Errorf("item %s: %+v", p, it)
		}
		if got := read(t, c, p); int64(len(got)) != it.Size {
			t.Errorf("%s: read %d bytes, listed %d", p, len(got), it.Size)
		}
	}
	if os.Getenv("NFS_TEST_NESTED") != "" && !nested {
		t.Errorf("subfolders not walked: %v", keys(items))
	}
	cfg.Settings["folder"] = "gibtsnicht"
	missing, err := Open(ctx, "nfs", cfg)
	if err == nil {
		err = missing.Check(ctx)
		missing.Close()
	}
	if err == nil {
		t.Fatal("missing folder must fail the check")
	}
	cfg.AllowPrivate = false
	if _, err := Open(ctx, "nfs", cfg); !errors.Is(err, ErrPrivateAddress) {
		t.Fatalf("private host must be refused: %v", err)
	}
}

func TestS3AgainstRealServer(t *testing.T) {
	endpoint := os.Getenv("S3_TEST_ENDPOINT")
	if endpoint == "" {
		t.Skip("S3_TEST_ENDPOINT not set (S3 server with bucket firma, files under Nachweise/, key tender / tender-local-only, see make up-sources)")
	}
	cfg := Config{Settings: map[string]string{"endpoint": endpoint, "bucket": "firma", "prefix": "Nachweise", "accessKeyId": "tender"},
		Secrets: map[string]string{"secretAccessKey": "tender-local-only"}, AllowPrivate: true}
	c, err := Open(context.Background(), "s3", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	items := collect(t, c)
	if len(items) == 0 {
		t.Fatal("no files under Nachweise/")
	}
	for p, it := range items {
		if it.Version == "" || !strings.HasPrefix(p, "Nachweise/") {
			t.Errorf("item %s: %+v", p, it)
		}
		if got := read(t, c, p); int64(len(got)) != it.Size {
			t.Errorf("%s: read %d bytes, listed %d", p, len(got), it.Size)
		}
	}
	cfg.Secrets["secretAccessKey"] = "falsch"
	bad, err := Open(context.Background(), "s3", cfg)
	if err == nil {
		err = bad.Check(context.Background())
	}
	if err == nil {
		t.Fatal("wrong secret must fail")
	}
}
