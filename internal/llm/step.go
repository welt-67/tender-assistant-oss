package llm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"

	"github.com/welt-67/tender-assistant/pkg/agent"
)

var ErrNoStepper = errors.New("llm: provider does not support tool calling")

type Stepper interface {
	Step(ctx context.Context, req agent.StepRequest, onText func(string)) (agent.StepResult, error)
}

func (g *Gateway) CanStep() bool {
	_, ok := g.provider.(Stepper)
	return ok
}

func (g *Gateway) Step(ctx context.Context, task string, req agent.StepRequest, onText func(string)) (agent.StepResult, error) {
	s, ok := g.provider.(Stepper)
	if !ok {
		return agent.StepResult{}, ErrNoStepper
	}
	ctx, span := otel.Tracer("tender-assistant/llm").Start(ctx, "llm."+task)
	defer span.End()
	span.SetAttributes(attribute.String("llm.provider", g.provider.Name()), attribute.Int("llm.tools", len(req.Tools)))

	streamed := false
	relay := func(d string) {
		streamed = true
		if onText != nil {
			onText(d)
		}
	}
	var res agent.StepResult
	var err error
	for attempt := 0; ; attempt++ {
		res, err = s.Step(ctx, req, relay)
		if err == nil || streamed || attempt >= g.retries || ctx.Err() != nil {
			break
		}
		slog.WarnContext(ctx, "llm step failed, retrying", "task", task, "attempt", attempt+1, "error", err)
		retryCount.Add(ctx, 1, metric.WithAttributes(attribute.String("task", task)))
		time.Sleep(time.Duration(attempt+1) * 500 * time.Millisecond)
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return agent.StepResult{}, fmt.Errorf("llm: %s: %w", task, err)
	}
	res.Usage.CostCents = g.Cost(res.Usage.Model, res.Usage.TokensIn, res.Usage.TokensOut)
	span.SetAttributes(attribute.String("llm.model", res.Usage.Model), attribute.Int("llm.tokens_in", res.Usage.TokensIn),
		attribute.Int("llm.tokens_out", res.Usage.TokensOut), attribute.Float64("llm.cost_cents", res.Usage.CostCents))
	return res, nil
}

func (g *Gateway) CheckBudget(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) error {
	return g.checkBudget(ctx, tx, tenantID)
}

func (g *Gateway) Record(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, tenderID *uuid.UUID, task, promptVersion string, u agent.Usage, took time.Duration, stepErr error) error {
	rec := CallRecord{Kind: "llm.call", Task: task, Provider: g.provider.Name(), Model: u.Model, PromptVersion: promptVersion,
		TenantID: tenantID, TenderID: tenderID, TokensIn: u.TokensIn, TokensOut: u.TokensOut, CostCents: u.CostCents,
		Duration: took, Err: stepErr}
	if stepErr == nil {
		if err := meter(ctx, tx, tenantID, tenderID, task, u.Model, u.TokensIn, u.TokensOut, u.CostCents); err != nil {
			return err
		}
	}
	return Observe(ctx, tx, rec)
}
