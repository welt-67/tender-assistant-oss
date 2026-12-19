package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"time"
	_ "time/tzdata"

	"github.com/welt-67/tender-assistant/internal/auth"
	"github.com/welt-67/tender-assistant/internal/db"
	"github.com/welt-67/tender-assistant/internal/evalflow"
	"github.com/welt-67/tender-assistant/internal/httpapi"
	"github.com/welt-67/tender-assistant/internal/ingest"
	"github.com/welt-67/tender-assistant/internal/llm"
	"github.com/welt-67/tender-assistant/internal/parser"
	"github.com/welt-67/tender-assistant/internal/pipeline"
	"github.com/welt-67/tender-assistant/internal/storage"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	data := flag.String("data", "build/eval/brandschutz", "output of scripts/eval/generate.py")
	url := flag.String("url", "", "base URL of a running stack (AUTH_MODE=dev, ADMIN_ENABLED=true); empty = in-process")
	tenant := flag.String("tenant", "", "tenant (X-Dev-Tenant); default from company.json, use demo for the web UI")
	format := flag.String("format", "auto", "auto, pdf (PDF/DOCX via sidecar) or txt")
	out := flag.String("out", "", "report directory (default build/eval/reports/<time>)")
	timeout := flag.Duration("timeout", 10*time.Minute, "max wait per analysis step")
	minRecall := flag.Float64("min-critical-recall", 0, "exit 1 if deadline + mandatory-criteria recall is below this (0..1)")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
	if err := run(ctx, *data, *url, *tenant, *format, *out, *timeout, *minRecall); err != nil {
		fmt.Fprintln(os.Stderr, "evalflow:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, data, url, tenant, format, out string, timeout time.Duration, minRecall float64) error {
	sidecar := env("SIDECAR_URL", "http://localhost:8001")
	if format == "auto" {
		format = "txt"
		if res, err := (&http.Client{Timeout: 2 * time.Second}).Get(sidecar + "/health"); err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				format = "pdf"
			}
		}
		if url != "" {
			format = "pdf"
		}
		if format == "txt" {
			fmt.Fprintf(os.Stderr, "evalflow: no parser sidecar at %s, using .txt files (PDF/DOCX parsing is not tested)\n", sidecar)
		}
	}
	if tenant == "" {
		var comp struct {
			Tenant string `json:"tenant"`
		}
		b, err := os.ReadFile(filepath.Join(data, "company.json"))
		if err != nil {
			return fmt.Errorf("%w (run python3 scripts/eval/generate.py first)", err)
		}
		_ = json.Unmarshal(b, &comp)
		tenant = comp.Tenant
	}

	if url == "" {
		dbURL := env("EVAL_DATABASE_URL", "postgres://tender:tender@localhost:5432/tender_test?sslmode=disable")
		store, err := db.Open(ctx, dbURL)
		if err != nil {
			return err
		}
		defer store.Close()

		if _, err := store.Pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
			return fmt.Errorf("reset %s: %w", dbURL, err)
		}
		if err := store.Migrate(ctx); err != nil {
			return err
		}
		gw, err := llm.FromEnv()
		if err != nil {
			return err
		}
		dir, err := os.MkdirTemp("", "evalflow-files-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		files := storage.FS{Dir: dir}
		srv := httptest.NewServer((&httpapi.Server{Store: store, Auth: auth.Dev{Store: store}, Files: files,
			Adapters: []ingest.Adapter{ingest.Fixtures{Dir: filepath.Join(data, "notices")}}, AdminEnabled: true, Gateway: gw}).Handler())
		defer srv.Close()
		w := &pipeline.Worker{Store: store, Files: files, Gateway: gw, Parser: parser.Client{SidecarURL: sidecar}}
		wctx, cancel := context.WithCancel(ctx)
		defer cancel()
		go w.Loop(wctx, 200*time.Millisecond)
		url = srv.URL
		fmt.Fprintf(os.Stderr, "evalflow: in-process run, LLM %s, documents as %s\n", gw.Provider(), format)
	}

	res, err := evalflow.Run(ctx, evalflow.Config{BaseURL: url, Tenant: tenant, DataDir: data, Format: format, Timeout: timeout,
		Log: func(f string, a ...any) { fmt.Fprintf(os.Stderr, "evalflow: "+f+"\n", a...) }})
	if res == nil {
		return err
	}
	if err != nil {
		res.Problems = append(res.Problems, "run stopped: "+err.Error())
	}
	if out == "" {
		out = filepath.Join("build", "eval", "reports", time.Now().Format("20060102-150405"))
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	md := evalflow.Markdown(res)
	js, _ := json.MarshalIndent(res, "", "  ")
	if err := os.WriteFile(filepath.Join(out, "report.md"), []byte(md), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "results.json"), js, 0o644); err != nil {
		return err
	}
	for _, k := range []string{"ready_for_review", "tender_critical_recall", "tender_all_facts_recall", "tender_facts_precision", "sources_verifiable",
		"checklist_items", "checklist_overall", "forms_complete", "alerts_recall", "library_facts_recall"} {
		s := res.Scores[k]
		fmt.Printf("%-28s %5.1f %%  (%d/%d)\n", k, s.Rate*100, s.Hit, s.Total)
	}
	fmt.Println("report:", filepath.Join(out, "report.md"))
	if err != nil {
		return err
	}
	if s := res.Scores["tender_critical_recall"]; minRecall > 0 && s.Rate < minRecall {
		return fmt.Errorf("critical recall %.1f %% below %.1f %%", s.Rate*100, minRecall*100)
	}
	return nil
}
