package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/welt-67/tender-assistant/internal/db"
)

type Principal struct {
	TenantID   uuid.UUID
	TenantName string
	Subject    string
	Email      string
}

var ErrUnauthenticated = errors.New("auth: unauthenticated")

type Authenticator interface {
	Authenticate(r *http.Request) (Principal, error)
}

type ctxKey struct{}

func With(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

func From(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok
}

type Dev struct{ Store *db.Store }

func (d Dev) Authenticate(r *http.Request) (Principal, error) {
	ext := r.Header.Get("X-Dev-Tenant")
	if ext == "" {
		ext = "demo"
	}
	return provision(r.Context(), d.Store, ext, "dev:"+ext, ext+"@example.invalid")
}

type OIDC struct {
	Store       *db.Store
	Verifier    *oidc.IDTokenVerifier
	TenantClaim string
}

func NewOIDC(ctx context.Context, store *db.Store, issuer, jwksURL, tenantClaim string) *OIDC {
	keys := oidc.NewRemoteKeySet(ctx, jwksURL)
	// Keycloak access tokens carry aud "account" unless an audience mapper is configured, so the client id
	// check is skipped; issuer, signature and expiry are still verified.
	v := oidc.NewVerifier(issuer, keys, &oidc.Config{SkipClientIDCheck: true})
	return &OIDC{Store: store, Verifier: v, TenantClaim: tenantClaim}
}

func (o *OIDC) Authenticate(r *http.Request) (Principal, error) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return Principal{}, ErrUnauthenticated
	}
	tok, err := o.Verifier.Verify(r.Context(), strings.TrimPrefix(h, "Bearer "))
	if err != nil {
		return Principal{}, fmt.Errorf("%w: %v", ErrUnauthenticated, err)
	}
	var claims map[string]any
	if err := tok.Claims(&claims); err != nil {
		return Principal{}, ErrUnauthenticated
	}
	tenant, _ := claims[o.TenantClaim].(string)
	if tenant == "" {
		return Principal{}, fmt.Errorf("%w: token has no %q claim", ErrUnauthenticated, o.TenantClaim)
	}
	email, _ := claims["email"].(string)
	return provision(r.Context(), o.Store, tenant, tok.Subject, email)
}

func provision(ctx context.Context, store *db.Store, externalID, subject, email string) (Principal, error) {
	p := Principal{Subject: subject, Email: email}
	err := store.System(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id, name FROM tenants WHERE external_id = $1`, externalID).Scan(&p.TenantID, &p.TenantName)
		if errors.Is(err, pgx.ErrNoRows) {
			p.TenantName = externalID
			if err := tx.QueryRow(ctx, `INSERT INTO tenants (name, external_id) VALUES ($1, $1) RETURNING id`, externalID).Scan(&p.TenantID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO profiles (tenant_id, nuts_prefixes) VALUES ($1, '{DEA}')`, p.TenantID); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO users (tenant_id, subject, email) VALUES ($1, $2, $3)
			ON CONFLICT (subject) DO UPDATE SET email = excluded.email`, p.TenantID, subject, email)
		return err
	})
	return p, err
}
