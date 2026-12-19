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
)

var ErrBudgetExceeded = errors.New("llm: tenant budget exceeded")

type Request struct {
	Task          string
	PromptVersion string
	System        string
	Input         string
	JSON          bool
}

type Response struct {
	Output    string
	Model     string
	TokensIn  int
	TokensOut int
}

type Provider interface {
	Name() string
	Complete(ctx context.Context, req Request) (Response, error)
}

type Price struct{ InCents, OutCents float64 }

type Gateway struct {
	provider Provider
	decider  Decider
	prices   map[string]Price
	retries  int
}

func NewGateway(p Provider, prices map[string]Price) *Gateway {
	return &Gateway{provider: p, prices: prices, retries: 2}
}

func (g *Gateway) Provider() string { return g.provider.Name() }

func (g *Gateway) Call(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, tenderID *uuid.UUID, req Request) (Response, error) {
	ctx, span := otel.Tracer("tender-assistant/llm").Start(ctx, "llm."+req.Task)
	defer span.End()
	span.SetAttributes(attribute.String("llm.provider", g.provider.Name()), attribute.String("llm.prompt_version", req.PromptVersion))
	start := time.Now()
	rec := CallRecord{Kind: "llm.call", Task: req.Task, Provider: g.provider.Name(), PromptVersion: req.PromptVersion,
		TenantID: tenantID, TenderID: tenderID}

	if err := g.checkBudget(ctx, tx, tenantID); err != nil {
		span.SetStatus(codes.Error, err.Error())
		rec.Err, rec.Duration = err, time.Since(start)
		_ = Observe(ctx, tx, rec)
		return Response{}, err
	}

	var resp Response
	var err error
	for attempt := 0; ; attempt++ {
		resp, err = g.provider.Complete(ctx, req)
		if err == nil || attempt >= g.retries || ctx.Err() != nil {
			break
		}
		slog.WarnContext(ctx, "llm call failed, retrying", "task", req.Task, "attempt", attempt+1, "error", err)
		retryCount.Add(ctx, 1, metric.WithAttributes(attribute.String("task", req.Task)))
		time.Sleep(time.Duration(attempt+1) * 500 * time.Millisecond)
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		rec.Err, rec.Duration = err, time.Since(start)
		_ = Observe(ctx, tx, rec)
		return Response{}, fmt.Errorf("llm: %s: %w", req.Task, err)
	}

	cost := g.Cost(resp.Model, resp.TokensIn, resp.TokensOut)
	span.SetAttributes(attribute.String("llm.model", resp.Model), attribute.Int("llm.tokens_in", resp.TokensIn),
		attribute.Int("llm.tokens_out", resp.TokensOut), attribute.Float64("llm.cost_cents", cost))
	if err := meter(ctx, tx, tenantID, tenderID, req.Task, resp.Model, resp.TokensIn, resp.TokensOut, cost); err != nil {
		return Response{}, err
	}
	rec.Model, rec.TokensIn, rec.TokensOut, rec.CostCents, rec.Duration = resp.Model, resp.TokensIn, resp.TokensOut, cost, time.Since(start)
	if err := Observe(ctx, tx, rec); err != nil {
		return Response{}, err
	}
	return resp, nil
}

func HasBudget(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (bool, error) {
	var budget int64
	var used float64
	err := tx.QueryRow(ctx, `SELECT t.budget_cents, coalesce((SELECT sum(cost_cents) FROM usage_events WHERE tenant_id = t.id), 0)
		FROM tenants t WHERE t.id = $1`, tenantID).Scan(&budget, &used)
	if err != nil {
		return false, fmt.Errorf("llm: budget lookup: %w", err)
	}
	return used < float64(budget), nil
}

func (g *Gateway) checkBudget(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) error {
	ok, err := HasBudget(ctx, tx, tenantID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrBudgetExceeded
	}
	return nil
}

func meter(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, tenderID *uuid.UUID, task, model string, in, out int, cost float64) error {
	_, err := tx.Exec(ctx, `INSERT INTO usage_events (tenant_id, tender_id, task, model, tokens_in, tokens_out, cost_cents)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, tenantID, tenderID, task, model, in, out, cost)
	if err != nil {
		return fmt.Errorf("llm: metering: %w", err)
	}
	return nil
}

func (g *Gateway) Cost(model string, in, out int) float64 {
	p, ok := g.prices[model]
	if !ok {
		for _, q := range g.prices {
			if q.InCents+q.OutCents > p.InCents+p.OutCents {
				p = q
			}
		}
	}
	return (float64(in)*p.InCents + float64(out)*p.OutCents) / 1e6
}

func EstimateTokens(s string) int { return (len(s) + 3) / 4 }
