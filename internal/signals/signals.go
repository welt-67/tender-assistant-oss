package signals

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

type State string

const (
	Started    State = "started"
	Progress   State = "progress"
	Done       State = "done"
	Failed     State = "failed"
	NeedsInput State = "needs_input"
)

const (
	ActorReader    = "reader"
	ActorAnalyst   = "analyst"
	ActorChecker   = "checker"
	ActorArchivist = "archivist"
	ActorScout     = "scout"
	ActorDigest    = "digest"
	ActorGateway   = "gateway"
	ActorIngest    = "ingest"
)

func User(subject string) string { return "user:" + subject }

type Message struct {
	Key    string         `json:"key"`
	Params map[string]any `json:"params,omitempty"`
}

type Signal struct {
	TenantID   *uuid.UUID
	Actor      string
	Kind       string
	State      State
	TenderID   *uuid.UUID
	DocumentID *uuid.UUID
	Subject    string
	Message    Message
	Data       map[string]any
	Supersedes *int64
}

type runKey struct{}

func Begin(ctx context.Context) context.Context {
	return context.WithValue(ctx, runKey{}, uuid.New())
}

func RunID(ctx context.Context) *uuid.UUID {
	if id, ok := ctx.Value(runKey{}).(uuid.UUID); ok {
		return &id
	}
	return nil
}

var emitted, _ = otel.Meter("tender-assistant/signals").Int64Counter("signals.emitted",
	metric.WithDescription("Signals appended to the signals table"), metric.WithUnit("{signal}"))

func Emit(ctx context.Context, tx pgx.Tx, s Signal) (int64, error) {
	if s.State == "" {
		s.State = Done
	}
	if s.Message.Key == "" {
		s.Message.Key = "signal." + s.Kind
	}
	if s.Data == nil {
		s.Data = map[string]any{}
	}
	msg, err := json.Marshal(s.Message)
	if err != nil {
		return 0, fmt.Errorf("signals: message: %w", err)
	}
	data, err := json.Marshal(s.Data)
	if err != nil {
		return 0, fmt.Errorf("signals: data: %w", err)
	}
	span := trace.SpanFromContext(ctx)
	traceID := ""
	if sc := span.SpanContext(); sc.HasTraceID() {
		traceID = sc.TraceID().String()
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO signals (tenant_id, actor, kind, state, tender_id, document_id, subject, run_id,
			message, data, trace_id, supersedes)
		VALUES (coalesce($1, nullif(current_setting('app.tenant_id', true), '')::uuid), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		RETURNING id`,
		s.TenantID, s.Actor, s.Kind, string(s.State), s.TenderID, s.DocumentID, s.Subject, RunID(ctx), msg, data, traceID,
		s.Supersedes).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("signals: emit %s: %w", s.Kind, err)
	}
	attrs := []attribute.KeyValue{attribute.String("signal.kind", s.Kind), attribute.String("signal.state", string(s.State)),
		attribute.String("signal.actor", actorClass(s.Actor))}
	emitted.Add(ctx, 1, metric.WithAttributes(attrs...))
	span.AddEvent("signal", trace.WithAttributes(append(attrs, attribute.Int64("signal.id", id))...))
	return id, nil
}

func actorClass(actor string) string {
	if len(actor) > 5 && actor[:5] == "user:" {
		return "user"
	}
	return actor
}

type txRunner interface {
	Tenant(ctx context.Context, tenantID uuid.UUID, fn func(pgx.Tx) error) error
	System(ctx context.Context, fn func(pgx.Tx) error) error
}

func EmitNow(ctx context.Context, store txRunner, s Signal) {
	run := func(tx pgx.Tx) error { _, err := Emit(ctx, tx, s); return err }
	var err error
	if s.TenantID != nil {
		err = store.Tenant(ctx, *s.TenantID, run)
	} else {
		err = store.System(ctx, run)
	}
	if err != nil {
		slog.WarnContext(ctx, "signal not recorded", "kind", s.Kind, "error", err)
	}
}

func Resolve(ctx context.Context, tx pgx.Tx, subject string) *int64 {
	var id int64
	err := tx.QueryRow(ctx, `SELECT s.id FROM signals s
		WHERE s.subject = $1 AND s.state = 'needs_input' AND NOT EXISTS (SELECT 1 FROM signals r WHERE r.supersedes = s.id)
		ORDER BY s.id DESC LIMIT 1`, subject).Scan(&id)
	if err != nil {
		return nil
	}
	return &id
}

func RegisterGauges(store txRunner) error {
	m := otel.Meter("tender-assistant/signals")
	openGauge, err := m.Int64ObservableGauge("review.open",
		metric.WithDescription("Unresolved needs_input signals, i.e. the review queue across all firms"), metric.WithUnit("{item}"))
	if err != nil {
		return err
	}
	_, err = m.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		return store.System(ctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT s.kind, count(*) FROM signals s
				WHERE s.state = 'needs_input' AND NOT EXISTS (SELECT 1 FROM signals r WHERE r.supersedes = s.id)
				GROUP BY s.kind`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var kind string
				var n int64
				if err := rows.Scan(&kind, &n); err != nil {
					return err
				}
				o.ObserveInt64(openGauge, n, metric.WithAttributes(attribute.String("signal.kind", kind)))
			}
			return rows.Err()
		})
	}, openGauge)
	return err
}

func Withdraw(ctx context.Context, tx pgx.Tx, tenderID uuid.UUID, actor string, kinds ...string) (int64, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO signals (tenant_id, actor, kind, state, tender_id, document_id, subject, run_id, message, data, supersedes)
		SELECT s.tenant_id, $2, 'review.withdrawn', 'done', s.tender_id, s.document_id, s.subject, $4,
			'{"key":"signal.review.withdrawn"}', jsonb_build_object('reason', 'rerun', 'kind', s.kind), s.id
		FROM signals s
		WHERE s.tender_id = $1 AND s.state = 'needs_input' AND s.kind = ANY($3)
			AND NOT EXISTS (SELECT 1 FROM signals r WHERE r.supersedes = s.id)`, tenderID, actor, kinds, RunID(ctx))
	if err != nil {
		return 0, fmt.Errorf("signals: withdraw: %w", err)
	}
	return tag.RowsAffected(), nil
}

func KeyParams(key string, params *map[string]any) Message {
	m := Message{Key: key}
	if params != nil {
		m.Params = *params
	}
	return m
}
