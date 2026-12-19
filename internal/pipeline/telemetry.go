package pipeline

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/welt-67/tender-assistant/internal/db"
)

var (
	meter           = otel.Meter("tender-assistant/pipeline")
	tracer          = otel.Tracer("tender-assistant/pipeline")
	jobCount, _     = meter.Int64Counter("pipeline.jobs", metric.WithDescription("Finished pipeline jobs by kind and outcome"), metric.WithUnit("{job}"))
	jobLatency, _   = meter.Float64Histogram("pipeline.job.duration", metric.WithDescription("Time from claim to finish"), metric.WithUnit("s"))
	queueWait, _    = meter.Float64Histogram("pipeline.queue.wait", metric.WithDescription("Time a job waited in the queue before a worker claimed it"), metric.WithUnit("s"))
	stageLatency, _ = meter.Float64Histogram("pipeline.stage.duration", metric.WithDescription("Duration of one pipeline stage"), metric.WithUnit("s"))
	parseCount, _   = meter.Int64Counter("parser.documents", metric.WithDescription("Parsed documents by outcome"), metric.WithUnit("{document}"))
	pageCount, _    = meter.Int64Counter("parser.pages", metric.WithDescription("Pages returned by the parser"), metric.WithUnit("{page}"))
	factCount, _    = meter.Int64Counter("extract.facts", metric.WithDescription("Extracted facts by kind and whether they need review"), metric.WithUnit("{fact}"))
	confidence, _   = meter.Float64Histogram("extract.confidence", metric.WithDescription("Confidence of extracted facts"),
		metric.WithExplicitBucketBoundaries(0.1, 0.3, 0.5, 0.6, 0.7, 0.8, 0.9, 0.95, 0.99))
	checklistItems, _ = meter.Int64Counter("checklist.items", metric.WithDescription("Checklist items after analysis by status"), metric.WithUnit("{item}"))
)

func RegisterGauges(store *db.Store) error {
	m := otel.Meter("tender-assistant/pipeline")
	queueDepth, err := m.Int64ObservableGauge("pipeline.queue.depth", metric.WithDescription("Pipeline jobs by state"), metric.WithUnit("{job}"))
	if err != nil {
		return err
	}
	_, err = m.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		return store.System(ctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT state, CASE WHEN document_id IS NULL THEN 'tender' ELSE 'document' END, count(*)
				FROM pipeline_jobs WHERE state IN ('queued', 'running') GROUP BY 1, 2`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var state, kind string
				var n int64
				if err := rows.Scan(&state, &kind, &n); err != nil {
					return err
				}
				o.ObserveInt64(queueDepth, n, metric.WithAttributes(attribute.String("state", state), attribute.String("job.kind", kind)))
			}
			return rows.Err()
		})
	}, queueDepth)
	return err
}
