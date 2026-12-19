package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/welt-67/tender-assistant/internal/alerts"
	"github.com/welt-67/tender-assistant/internal/db"
	"github.com/welt-67/tender-assistant/internal/scan"
	"github.com/welt-67/tender-assistant/internal/signals"
)

type RawNotice struct {
	Source   string
	SourceID string
	Payload  json.RawMessage
}

type Notice struct {
	Source, SourceID, Title, Description, Buyer, Place, NUTS, Procedure, PortalURL string
	Version                                                                        int
	CPV                                                                            []string
	ValueCents                                                                     *int64
	DeadlineAt                                                                     *time.Time
	PublishedAt                                                                    time.Time
	Raw                                                                            json.RawMessage
}

type Adapter interface {
	Name() string
	Fetch(ctx context.Context, since time.Time) ([]RawNotice, error)
	Normalize(raw RawNotice, now time.Time) (Notice, error)
}

type Result struct{ Fetched, Created, Alerts int }

var (
	ingestMeter      = otel.Meter("tender-assistant/ingest")
	tracer           = otel.Tracer("tender-assistant/ingest")
	noticeCount, _   = ingestMeter.Int64Counter("ingest.notices", metric.WithDescription("Notices per source by outcome"), metric.WithUnit("{notice}"))
	sourceRuns, _    = ingestMeter.Int64Counter("ingest.source.runs", metric.WithDescription("Source fetches by outcome"), metric.WithUnit("{run}"))
	sourceLatency, _ = ingestMeter.Float64Histogram("ingest.source.duration", metric.WithDescription("Fetch and upsert time per source"), metric.WithUnit("s"))
)

type sourceStats struct{ fetched, created, updated, unchanged, invalid int }

func Run(ctx context.Context, store *db.Store, adapters []Adapter) (Result, error) {
	ctx = signals.Begin(ctx)
	ctx, span := tracer.Start(ctx, "ingest.run")
	defer span.End()
	var res Result
	var changed []uuid.UUID
	now := time.Now()
	for _, a := range adapters {
		ids, st, err := runSource(ctx, store, a, now)
		res.Fetched += st.fetched
		res.Created += st.created
		changed = append(changed, ids...)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return res, err
		}
	}
	created, err := alerts.MatchNotices(ctx, store, changed)
	res.Alerts = created
	if err != nil {
		span.RecordError(err)
		return res, err
	}
	span.SetAttributes(attribute.Int("ingest.fetched", res.Fetched), attribute.Int("ingest.created", res.Created),
		attribute.Int("ingest.alerts", res.Alerts))
	return res, scan.Notices(ctx, store, changed)
}

func runSource(ctx context.Context, store *db.Store, a Adapter, now time.Time) ([]uuid.UUID, sourceStats, error) {
	ctx, span := tracer.Start(ctx, "ingest.source", trace.WithAttributes(attribute.String("ingest.source", a.Name())))
	defer span.End()
	start := time.Now()
	var st sourceStats
	var changed []uuid.UUID
	err := func() error {
		raws, err := a.Fetch(ctx, now.AddDate(0, 0, -30))
		if err != nil {
			return fmt.Errorf("ingest %s: %w", a.Name(), err)
		}
		st.fetched = len(raws)
		for _, raw := range raws {
			n, err := a.Normalize(raw, now)
			if err != nil {
				st.invalid++
				slog.WarnContext(ctx, "ingest: skipping notice", "source", a.Name(), "id", raw.SourceID, "error", err)
				continue
			}
			id, isNew, err := upsert(ctx, store, n)
			if err != nil {
				return err
			}
			switch {
			case id == uuid.Nil:
				st.unchanged++
			case isNew:
				st.created++
				changed = append(changed, id)
			default:
				st.updated++
				changed = append(changed, id)
			}
		}
		return nil
	}()
	source := attribute.String("ingest.source", a.Name())
	for outcome, n := range map[string]int{"fetched": st.fetched, "created": st.created, "updated": st.updated,
		"unchanged": st.unchanged, "invalid": st.invalid} {
		noticeCount.Add(ctx, int64(n), metric.WithAttributes(source, attribute.String("outcome", outcome)))
	}
	outcome, state := "ok", signals.Done
	data := map[string]any{"source": a.Name(), "fetched": st.fetched, "created": st.created, "updated": st.updated,
		"unchanged": st.unchanged, "invalid": st.invalid, "duration_ms": time.Since(start).Milliseconds()}
	if err != nil {
		outcome, state = "error", signals.Failed
		data["error"] = err.Error()
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	sourceRuns.Add(ctx, 1, metric.WithAttributes(source, attribute.String("outcome", outcome)))
	sourceLatency.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(source))
	signals.EmitNow(ctx, store, signals.Signal{Actor: signals.ActorIngest, Kind: "ingest.source", State: state,
		Subject: "source:" + a.Name(), Data: data})
	return changed, st, err
}

func upsert(ctx context.Context, store *db.Store, n Notice) (uuid.UUID, bool, error) {
	var id uuid.UUID
	var inserted bool
	err := store.System(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO notices (source, source_id, version, title, description, buyer, place, cpv, nuts,
				procedure, value_cents, deadline_at, published_at, portal_url, raw)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
			ON CONFLICT (source, source_id) DO UPDATE SET version = GREATEST(excluded.version, notices.version + 1), title = excluded.title,
				description = excluded.description, buyer = excluded.buyer, place = excluded.place, cpv = excluded.cpv,
				nuts = excluded.nuts, procedure = excluded.procedure, value_cents = excluded.value_cents,
				deadline_at = excluded.deadline_at, portal_url = excluded.portal_url, raw = excluded.raw, updated_at = now()
				WHERE notices.version < excluded.version OR notices.raw IS DISTINCT FROM excluded.raw
			RETURNING id, (xmax = 0)`,
			n.Source, n.SourceID, n.Version, n.Title, n.Description, n.Buyer, n.Place, n.CPV, n.NUTS, n.Procedure,
			n.ValueCents, n.DeadlineAt, n.PublishedAt, n.PortalURL, n.Raw).Scan(&id, &inserted)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	return id, inserted, err
}

type Fixtures struct{ Dir string }

type fixture struct {
	ID               string   `json:"id"`
	Version          int      `json:"version"`
	Title            string   `json:"title"`
	Description      string   `json:"description"`
	Buyer            string   `json:"buyer"`
	Place            string   `json:"place"`
	CPV              []string `json:"cpv"`
	NUTS             string   `json:"nuts"`
	Procedure        string   `json:"procedure"`
	EstimatedValue   *int64   `json:"estimatedValueEur"`
	DeadlineInDays   *int     `json:"deadlineInDays"`
	PublishedDaysAgo int      `json:"publishedDaysAgo"`
	URL              string   `json:"url"`
}

func (f Fixtures) Name() string { return "fixtures" }

func (f Fixtures) Fetch(_ context.Context, _ time.Time) ([]RawNotice, error) {
	paths, err := filepath.Glob(filepath.Join(f.Dir, "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	var out []RawNotice
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		var list []json.RawMessage
		if err := json.Unmarshal(b, &list); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		for _, item := range list {
			var head struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(item, &head)
			out = append(out, RawNotice{Source: "fixtures", SourceID: head.ID, Payload: item})
		}
	}
	return out, nil
}

var procedures = map[string]string{"open": "procedure.open", "restricted": "procedure.restricted",
	"negotiated": "procedure.negotiated", "public": "procedure.public_vob", "limited": "procedure.limited_vob"}

func (f Fixtures) Normalize(raw RawNotice, now time.Time) (Notice, error) {
	var fx fixture
	if err := json.Unmarshal(raw.Payload, &fx); err != nil {
		return Notice{}, err
	}
	if fx.ID == "" || fx.Title == "" || fx.Buyer == "" {
		return Notice{}, fmt.Errorf("fixture missing id, title or buyer")
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 10, 0, 0, 0, berlin)
	n := Notice{Source: raw.Source, SourceID: fx.ID, Version: max(fx.Version, 1), Title: fx.Title, Description: fx.Description,
		Buyer: fx.Buyer, Place: fx.Place, CPV: fx.CPV, NUTS: fx.NUTS, PortalURL: fx.URL, Raw: raw.Payload,
		PublishedAt: day.AddDate(0, 0, -fx.PublishedDaysAgo), Procedure: "procedure.open"}
	if p, ok := procedures[fx.Procedure]; ok {
		n.Procedure = p
	}
	if fx.EstimatedValue != nil {
		c := *fx.EstimatedValue * 100
		n.ValueCents = &c
	}
	if fx.DeadlineInDays != nil {
		d := day.AddDate(0, 0, *fx.DeadlineInDays)
		n.DeadlineAt = &d
	}
	if n.CPV == nil {
		n.CPV = []string{}
	}
	return n, nil
}

var berlin = func() *time.Location {
	l, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return time.FixedZone("CET", 3600)
	}
	return l
}()
