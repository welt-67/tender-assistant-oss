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

	"github.com/welt-67/tender-assistant/internal/signals"
)

var ErrNoDecider = errors.New("llm: decision model not configured")

type QuestionType string

const (
	Predicate QuestionType = "predicate"
	Choice    QuestionType = "choice"
	Score     QuestionType = "score"
)

// Limits follow the strictest provider we support, today OpenAI's Decisions API
// (developers.openai.com/api/docs/guides/decisions, read 2026-12-17).
const (
	MaxQuestions  = 400
	MinChoices    = 2
	MaxChoices    = 255
	MinLevels     = 2
	MaxLevels     = 10
	DecisionOther = "other"
)

type Option struct {
	Value       string
	Description string
}

type Level struct {
	Label       string
	Description string
}

type Question struct {
	Type         QuestionType
	Name         string
	Instructions string
	Choices      []Option
	Levels       []Level
}

type DecideRequest struct {
	Task            string
	QuestionVersion string
	Input           string
	Questions       []Question
	CacheKey        string
}

type Answer struct {
	Name          string
	Type          QuestionType
	Refused       bool
	Probability   float64
	Choice        string
	Score         float64
	Confidence    float64
	Probabilities map[string]float64
}

type DecideResponse struct {
	Answers      []Answer
	Model        string
	TokensIn     int
	CachedTokens int
}

func (r DecideResponse) Get(name string) (Answer, bool) {
	for _, a := range r.Answers {
		if a.Name == name {
			return a, true
		}
	}
	return Answer{}, false
}

type Decider interface {
	Name() string
	Decide(ctx context.Context, req DecideRequest) (DecideResponse, error)
}

func (g *Gateway) WithDecider(d Decider) *Gateway {
	g.decider = d
	return g
}

func (g *Gateway) AddPrice(model string, p Price) {
	if g.prices == nil {
		g.prices = map[string]Price{}
	}
	g.prices[model] = p
}

func (g *Gateway) CanDecide() bool { return g.decider != nil }

func (r DecideRequest) Validate() error {
	if len(r.Questions) == 0 || len(r.Questions) > MaxQuestions {
		return fmt.Errorf("llm: %d questions, want 1..%d", len(r.Questions), MaxQuestions)
	}
	seen := map[string]bool{}
	for _, q := range r.Questions {
		if q.Name == "" || seen[q.Name] {
			return fmt.Errorf("llm: question name %q empty or duplicate", q.Name)
		}
		seen[q.Name] = true
		switch q.Type {
		case Predicate:
		case Choice:
			if len(q.Choices) < MinChoices || len(q.Choices) > MaxChoices {
				return fmt.Errorf("llm: question %q has %d choices, want %d..%d", q.Name, len(q.Choices), MinChoices, MaxChoices)
			}
		case Score:
			if len(q.Levels) < MinLevels || len(q.Levels) > MaxLevels {
				return fmt.Errorf("llm: question %q has %d levels, want %d..%d", q.Name, len(q.Levels), MinLevels, MaxLevels)
			}
		default:
			return fmt.Errorf("llm: question %q has unknown type %q", q.Name, q.Type)
		}
	}
	return nil
}

func (g *Gateway) Decide(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, tenderID *uuid.UUID, req DecideRequest) (DecideResponse, error) {
	if g.decider == nil {
		return DecideResponse{}, ErrNoDecider
	}
	if err := req.Validate(); err != nil {
		return DecideResponse{}, err
	}
	ctx, span := otel.Tracer("tender-assistant/llm").Start(ctx, "decide."+req.Task)
	defer span.End()
	span.SetAttributes(attribute.String("llm.provider", g.decider.Name()), attribute.String("llm.prompt_version", req.QuestionVersion),
		attribute.Int("decide.questions", len(req.Questions)))
	start := time.Now()
	rec := CallRecord{Kind: "decision.batch", Task: req.Task, Provider: g.decider.Name(), PromptVersion: req.QuestionVersion,
		TenantID: tenantID, TenderID: tenderID, Extra: map[string]any{"question_version": req.QuestionVersion, "questions": len(req.Questions)}}

	if err := g.checkBudget(ctx, tx, tenantID); err != nil {
		span.SetStatus(codes.Error, err.Error())
		rec.Err, rec.Duration = err, time.Since(start)
		_ = Observe(ctx, tx, rec)
		return DecideResponse{}, err
	}

	var resp DecideResponse
	var err error
	for attempt := 0; ; attempt++ {
		resp, err = g.decider.Decide(ctx, req)
		if err == nil || attempt >= g.retries || ctx.Err() != nil {
			break
		}
		slog.WarnContext(ctx, "decision call failed, retrying", "task", req.Task, "attempt", attempt+1, "error", err)
		retryCount.Add(ctx, 1, metric.WithAttributes(attribute.String("task", req.Task)))
		time.Sleep(time.Duration(attempt+1) * 500 * time.Millisecond)
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		rec.Err, rec.Duration = err, time.Since(start)
		_ = Observe(ctx, tx, rec)
		return DecideResponse{}, fmt.Errorf("llm: decide %s: %w", req.Task, err)
	}

	// Output is not billed by OpenAI's decision endpoint; cached input is metered at the full price until the discount
	// is confirmed on our own invoices (conservative, like unknown models in Cost).
	cost := g.Cost(resp.Model, resp.TokensIn, 0)
	span.SetAttributes(attribute.String("llm.model", resp.Model), attribute.Int("llm.tokens_in", resp.TokensIn),
		attribute.Int("llm.tokens_cached", resp.CachedTokens), attribute.Float64("llm.cost_cents", cost))
	if err := meter(ctx, tx, tenantID, tenderID, req.Task, resp.Model, resp.TokensIn, 0, cost); err != nil {
		return DecideResponse{}, err
	}
	rec.Model, rec.TokensIn, rec.TokensCached, rec.CostCents, rec.Duration = resp.Model, resp.TokensIn, resp.CachedTokens, cost, time.Since(start)
	if err := Observe(ctx, tx, rec); err != nil {
		return DecideResponse{}, err
	}
	if err := g.emitAnswers(ctx, tx, tenantID, tenderID, req, resp); err != nil {
		return DecideResponse{}, err
	}
	return resp, nil
}

func (g *Gateway) emitAnswers(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, tenderID *uuid.UUID, req DecideRequest, resp DecideResponse) error {
	for _, a := range resp.Answers {
		probability := a.Probability
		if a.Type == Choice {
			probability = a.Probabilities[a.Choice]
		}
		if a.Type == Score {
			probability = a.Confidence
		}
		decisionProb.Record(ctx, probability, metric.WithAttributes(attribute.String("task", req.Task),
			attribute.String("decision.type", string(a.Type)), attribute.Bool("decision.refused", a.Refused)))
		if _, err := signals.Emit(ctx, tx, signals.Signal{TenantID: &tenantID, Actor: signals.ActorGateway, Kind: "decision.made",
			TenderID: tenderID, Subject: "question:" + a.Name, Data: map[string]any{"task": req.Task, "question_version": req.QuestionVersion,
				"type": a.Type, "choice": a.Choice, "score": a.Score, "probability": probability, "refused": a.Refused, "model": resp.Model}}); err != nil {
			return err
		}
	}
	return nil
}
