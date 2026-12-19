package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/welt-67/tender-assistant/internal/alerts"
	"github.com/welt-67/tender-assistant/internal/auth"
	"github.com/welt-67/tender-assistant/internal/db"
	"github.com/welt-67/tender-assistant/internal/httpapi"
	"github.com/welt-67/tender-assistant/internal/ingest"
	"github.com/welt-67/tender-assistant/internal/llm"
	"github.com/welt-67/tender-assistant/internal/parser"
	"github.com/welt-67/tender-assistant/internal/pipeline"
	"github.com/welt-67/tender-assistant/internal/seed"
	"github.com/welt-67/tender-assistant/internal/signals"
	"github.com/welt-67/tender-assistant/internal/sources"
	"github.com/welt-67/tender-assistant/internal/storage"
	"github.com/welt-67/tender-assistant/internal/telemetry"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, cmd); err != nil {
		slog.Error("fatal", "cmd", cmd, "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cmd string) error {
	shutdown, err := telemetry.Init(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = shutdown(context.Background()) }()

	store, err := db.Open(ctx, env("DATABASE_URL", "postgres://tender:tender@localhost:5432/tender?sslmode=disable"))
	if err != nil {
		return err
	}
	defer store.Close()

	adapters, err := ingestAdapters(env("INGEST_SOURCES", "fixtures"))
	if err != nil {
		return err
	}
	mailer := alerts.Mailer{Addr: env("SMTP_ADDR", "localhost:1025"), From: env("MAIL_FROM", "alerts@tender-assistant.local")}
	appURL := env("APP_URL", "http://localhost:8090")
	secretKey := os.Getenv("SOURCE_SECRET_KEY")
	if keyFile := os.Getenv("SOURCE_SECRET_KEY_FILE"); secretKey == "" && keyFile != "" {
		if secretKey, err = sources.KeyFromFile(keyFile); err != nil {
			return fmt.Errorf("source secret key: %w", err)
		}
	}
	sealer, err := sources.NewSealer(secretKey)
	if err != nil {
		return err
	}
	files := storage.FS{Dir: env("STORAGE_DIR", "data/files")}
	docSources := &sources.Service{Store: store, Blobs: files, Sealer: sealer,
		AllowPrivate: env("SOURCE_ALLOW_PRIVATE_HOSTS", "false") == "true"}

	switch cmd {
	case "migrate":
		return store.Migrate(ctx)
	case "seed":
		_, err := seed.Demo(ctx, store, env("DEMO_DIGEST_EMAIL", "demo@muster-brandschutz.example"))
		return err
	case "ingest":
		res, err := ingest.Run(ctx, store, adapters)
		slog.Info("ingest done", "fetched", res.Fetched, "created", res.Created, "alerts", res.Alerts)
		return err
	case "digest":
		n, err := alerts.Digest(ctx, store, mailer, appURL)
		slog.Info("digest done", "sent", n)
		return err
	case "serve":
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}

	if env("MIGRATE_ON_START", "true") == "true" {
		if err := store.Migrate(ctx); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	if env("SEED_DEMO", "false") == "true" {
		if _, err := seed.Demo(ctx, store, env("DEMO_DIGEST_EMAIL", "demo@muster-brandschutz.example")); err != nil {
			return fmt.Errorf("seed: %w", err)
		}
	}

	roles := map[string]bool{}
	for _, r := range strings.Split(env("ROLES", "api,worker"), ",") {
		roles[strings.TrimSpace(r)] = true
	}
	var wg sync.WaitGroup
	errc := make(chan error, 2)

	if roles["worker"] {
		gw, err := llm.FromEnv()
		if err != nil {
			return err
		}
		w := &pipeline.Worker{Store: store, Gateway: gw, Files: files,
			Parser: parser.Client{SidecarURL: env("SIDECAR_URL", "http://localhost:8001")}}
		if err := pipeline.RegisterGauges(store); err != nil {
			return fmt.Errorf("pipeline gauges: %w", err)
		}
		if err := signals.RegisterGauges(store); err != nil {
			return fmt.Errorf("signal gauges: %w", err)
		}
		slog.Info("worker started", "llm", gw.Provider())
		wg.Add(3)
		go func() { defer wg.Done(); w.Loop(ctx, 2*time.Second) }()
		go func() { defer wg.Done(); docSources.Loop(ctx, 15*time.Second) }()
		go func() { defer wg.Done(); schedule(ctx, store, adapters, mailer, appURL) }()
	}
	if roles["api"] {
		srv, err := newHTTPServer(ctx, store, adapters, mailer, appURL, files, docSources)
		if err != nil {
			return err
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			slog.Info("api listening", "addr", srv.Addr)
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errc <- err
			}
		}()
		go func() {
			<-ctx.Done()
			sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = srv.Shutdown(sctx)
		}()
	}
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	wg.Wait()
	return nil
}

func newHTTPServer(ctx context.Context, store *db.Store, adapters []ingest.Adapter, mailer alerts.Mailer, appURL string, files storage.FS, docSources *sources.Service) (*http.Server, error) {
	var authn auth.Authenticator
	authMode := env("AUTH_MODE", "dev")
	switch authMode {
	case "dev":
		slog.Warn("AUTH_MODE=dev: every request is the demo tenant; never use this outside local development")
		authn = auth.Dev{Store: store}
	case "oidc":
		authn = auth.NewOIDC(ctx, store, env("OIDC_ISSUER", "http://localhost:8081/realms/tender"),
			env("OIDC_JWKS_URL", "http://localhost:8081/realms/tender/protocol/openid-connect/certs"), env("OIDC_TENANT_CLAIM", "tenant"))
	default:
		return nil, fmt.Errorf("unknown AUTH_MODE %q", authMode)
	}
	gw, err := llm.FromEnv()
	if err != nil {
		return nil, err
	}
	api := &httpapi.Server{Store: store, Auth: authn, Files: files,
		Adapters: adapters, Mailer: mailer, AppURL: appURL, AdminEnabled: env("ADMIN_ENABLED", "false") == "true", Gateway: gw, Sources: docSources}

	webConfig, _ := json.Marshal(map[string]any{
		"authMode":     authMode,
		"keycloakUrl":  env("WEB_KEYCLOAK_URL", "http://localhost:8081"),
		"realm":        env("WEB_KEYCLOAK_REALM", "tender"),
		"clientId":     env("WEB_KEYCLOAK_CLIENT", "tender-web"),
		"adminEnabled": api.AdminEnabled,
	})
	mux := http.NewServeMux()
	mux.Handle("/api/", api.Handler())
	mux.HandleFunc("GET /config.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(webConfig)
	})
	if dir := env("WEB_DIR", ""); dir != "" {
		mux.Handle("/", spa(dir))
	}
	return &http.Server{Addr: ":" + env("PORT", "8090"), Handler: otelhttp.NewHandler(mux, "http"), ReadHeaderTimeout: 10 * time.Second}, nil
}

func spa(dir string) http.Handler {
	fs := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(dir, filepath.Clean("/"+r.URL.Path))
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			fs.ServeHTTP(w, r)
			return
		}
		if st, err := os.Stat(p + ".html"); err == nil && !st.IsDir() {
			http.ServeFile(w, r, p+".html")
			return
		}
		http.ServeFile(w, r, filepath.Join(dir, "index.html"))
	})
}

func schedule(ctx context.Context, store *db.Store, adapters []ingest.Adapter, mailer alerts.Mailer, appURL string) {
	interval, err := time.ParseDuration(env("INGEST_INTERVAL", "1h"))
	if err != nil {
		interval = time.Hour
	}
	hour, _ := strconv.Atoi(env("DIGEST_HOUR", "7"))
	berlin, _ := time.LoadLocation("Europe/Berlin")
	lastIngest := time.Time{}
	lastDigest := ""
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		now := time.Now()
		if now.Sub(lastIngest) >= interval {
			res, err := ingest.Run(ctx, store, adapters)
			if err != nil {
				slog.Error("scheduled ingest failed", "error", err)
			} else {
				slog.Info("scheduled ingest", "fetched", res.Fetched, "created", res.Created, "alerts", res.Alerts)
			}
			lastIngest = now
		}
		local := now.In(berlin)
		if day := local.Format("2006-01-02"); local.Hour() >= hour && lastDigest != day {
			n, err := alerts.Digest(ctx, store, mailer, appURL)
			if err != nil {
				slog.Error("scheduled digest failed", "error", err)
			} else {
				slog.Info("scheduled digest", "sent", n)
			}
			lastDigest = day
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func ingestAdapters(list string) ([]ingest.Adapter, error) {
	var out []ingest.Adapter
	for _, name := range strings.Split(list, ",") {
		switch strings.TrimSpace(name) {
		case "":
		case "fixtures":
			out = append(out, ingest.Fixtures{Dir: env("FIXTURES_DIR", "fixtures/notices")})
		case "vergabe-nrw":
			every, err := time.ParseDuration(env("NRW_MIN_INTERVAL", "6h"))
			if err != nil {
				return nil, fmt.Errorf("NRW_MIN_INTERVAL: %w", err)
			}
			out = append(out, ingest.NewVergabeNRW(every))
		default:
			return nil, fmt.Errorf("INGEST_SOURCES: unknown source %q (want fixtures, vergabe-nrw)", name)
		}
	}
	return out, nil
}
