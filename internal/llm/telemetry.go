package llm

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/welt-67/tender-assistant/internal/signals"
)

var (
	llmMeter        = otel.Meter("tender-assistant/llm")
	callCount, _    = llmMeter.Int64Counter("llm.calls", metric.WithDescription("Model calls by task, model and outcome"), metric.WithUnit("{call}"))
	tokenCount, _   = llmMeter.Int64Counter("llm.tokens", metric.WithDescription("Tokens by task, model and direction"), metric.WithUnit("{token}"))
	costCount, _    = llmMeter.Float64Counter("llm.cost", metric.WithDescription("Metered model cost per firm"), metric.WithUnit("{cent}"))
	callLatency, _  = llmMeter.Float64Histogram("llm.duration", metric.WithDescription("Model call latency including retries"), metric.WithUnit("s"))
	retryCount, _   = llmMeter.Int64Counter("llm.retries", metric.WithDescription("Retried model calls"), metric.WithUnit("{retry}"))
	decisionProb, _ = llmMeter.Float64Histogram("decision.probability", metric.WithDescription("Probability of decision-model answers"),
		metric.WithExplicitBucketBoundaries(0.05, 0.1, 0.2, 0.3, 0.5, 0.7, 0.8, 0.9, 0.95, 0.99))
)

type CallRecord struct {
	Kind          string
	Task          string
	Provider      string
	Model         string
	PromptVersion string
	TenantID      uuid.UUID
	TenderID      *uuid.UUID
	TokensIn      int
	TokensOut     int
	TokensCached  int
	CostCents     float64
	Duration      time.Duration
	Err           error
	Extra         map[string]any
}

func outcome(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, ErrBudgetExceeded):
		return "budget_exceeded"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	default:
		return "error"
	}
}

func Observe(ctx context.Context, tx pgx.Tx, r CallRecord) error {
	base := []attribute.KeyValue{attribute.String("llm.kind", r.Kind), attribute.String("task", r.Task),
		attribute.String("llm.provider", r.Provider), attribute.String("llm.model", r.Model)}
	callCount.Add(ctx, 1, metric.WithAttributes(append(base, attribute.String("outcome", outcome(r.Err)))...))
	callLatency.Record(ctx, r.Duration.Seconds(), metric.WithAttributes(base...))
	if r.Err != nil {
		return nil
	}
	tokenCount.Add(ctx, int64(r.TokensIn), metric.WithAttributes(append(base, attribute.String("direction", "in"))...))
	if r.TokensOut > 0 {
		tokenCount.Add(ctx, int64(r.TokensOut), metric.WithAttributes(append(base, attribute.String("direction", "out"))...))
	}
	if r.TokensCached > 0 {
		tokenCount.Add(ctx, int64(r.TokensCached), metric.WithAttributes(append(base, attribute.String("direction", "cached"))...))
	}
	costCount.Add(ctx, r.CostCents, metric.WithAttributes(append(base, attribute.String("tenant.id", r.TenantID.String()))...))
	data := map[string]any{"task": r.Task, "provider": r.Provider, "model": r.Model, "prompt_version": r.PromptVersion,
		"tokens_in": r.TokensIn, "tokens_out": r.TokensOut, "tokens_cached": r.TokensCached, "cost_cents": r.CostCents,
		"duration_ms": r.Duration.Milliseconds()}
	for k, v := range r.Extra {
		data[k] = v
	}
	_, err := signals.Emit(ctx, tx, signals.Signal{TenantID: &r.TenantID, Actor: signals.ActorGateway, Kind: r.Kind,
		TenderID: r.TenderID, Subject: "task:" + r.Task, Data: data})
	return err
}
