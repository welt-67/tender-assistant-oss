package httpapi

import (
	"context"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/welt-67/tender-assistant/internal/db"
	"github.com/welt-67/tender-assistant/internal/signals"
	"github.com/welt-67/tender-assistant/pkg/agent"
)

var agentTracer = otel.Tracer("tender-assistant/agent")

const assistantActor = "assistant"

func chatToolSignals(store *db.Store, tenant uuid.UUID, tender *uuid.UUID, thread uuid.UUID) agent.Middleware {
	return func(next agent.Exec) agent.Exec {
		return func(ctx context.Context, tool *agent.Tool, call agent.ToolCall) agent.ToolResult {
			ctx, span := agentTracer.Start(ctx, "agent.tool."+call.Name)
			defer span.End()
			span.SetAttributes(attribute.String("agent.tool", call.Name), attribute.Bool("agent.tool.mutates", tool.Mutates))
			start := time.Now()
			r := next(ctx, tool, call)
			state := signals.Done
			if r.IsError {
				state = signals.Failed
				span.SetStatus(codes.Error, "tool error")
			}
			signals.EmitNow(context.WithoutCancel(ctx), store, signals.Signal{TenantID: &tenant, Actor: assistantActor,
				Kind: "agent.tool", State: state, TenderID: tender, Subject: "chat:" + thread.String(),
				Data: map[string]any{"tool": call.Name, "duration_ms": time.Since(start).Milliseconds()}})
			return r
		}
	}
}
