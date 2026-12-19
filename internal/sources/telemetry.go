package sources

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

var (
	meter           = otel.Meter("tender-assistant/sources")
	tracer          = otel.Tracer("tender-assistant/sources")
	syncCount, _    = meter.Int64Counter("sources.syncs", metric.WithDescription("Finished source syncs by plugin kind and outcome"), metric.WithUnit("{sync}"))
	syncDuration, _ = meter.Float64Histogram("sources.sync.duration", metric.WithDescription("Duration of one source sync"), metric.WithUnit("s"))
	fileCount, _    = meter.Int64Counter("sources.files", metric.WithDescription("Files seen during source syncs by plugin kind and outcome"), metric.WithUnit("{file}"))
)

func outcome(kind, result string) metric.MeasurementOption {
	return metric.WithAttributes(attribute.String("source.kind", kind), attribute.String("outcome", result))
}

func span(ctx context.Context, name, kind string) (context.Context, func(error)) {
	ctx, sp := tracer.Start(ctx, name, trace.WithAttributes(attribute.String("source.kind", kind)))
	return ctx, func(err error) {
		if err != nil {
			sp.RecordError(err)
			sp.SetStatus(codes.Error, err.Error())
		}
		sp.End()
	}
}
