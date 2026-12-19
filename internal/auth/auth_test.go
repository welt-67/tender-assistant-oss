package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/welt-67/tender-assistant/internal/db"
)

func TestOIDC(t *testing.T) {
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
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	jwk := jose.JSONWebKey{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{jwk}})
	}))
	defer jwks.Close()
	signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "k1"}}, nil)
	issuer := "http://localhost:8081/realms/tender"
	token := func(iss string, claims map[string]any) string {
		std := jwt.Claims{Issuer: iss, Subject: "user-1", Expiry: jwt.NewNumericDate(time.Now().Add(time.Hour)), Audience: jwt.Audience{"account"}}
		s, err := jwt.Signed(signer).Claims(std).Claims(claims).Serialize()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	o := NewOIDC(ctx, store, issuer, jwks.URL, "tenant")
	req := func(tok string) *http.Request {
		r := httptest.NewRequest("GET", "/api/me", nil)
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		return r
	}
	p, err := o.Authenticate(req(token(issuer, map[string]any{"tenant": "oidc-test", "email": "a@example.invalid"})))
	if err != nil || p.TenantName != "oidc-test" || p.Email != "a@example.invalid" {
		t.Fatalf("valid token: %+v %v", p, err)
	}
	if _, err := o.Authenticate(req(token("http://evil.example/realms/tender", map[string]any{"tenant": "oidc-test"}))); err == nil {
		t.Error("wrong issuer accepted")
	}
	if _, err := o.Authenticate(req(token(issuer, map[string]any{}))); err == nil {
		t.Error("token without tenant claim accepted")
	}
	if _, err := o.Authenticate(req("")); err == nil {
		t.Error("missing token accepted")
	}
}
