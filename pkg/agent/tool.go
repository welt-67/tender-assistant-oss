package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type Tool struct {
	ToolSpec
	Mutates bool
	Timeout time.Duration
	Run     func(ctx context.Context, args json.RawMessage) (any, error)
}

type ToolError struct{ Message string }

func (e ToolError) Error() string { return e.Message }

func Refuse(format string, args ...any) error {
	return ToolError{Message: fmt.Sprintf(format, args...)}
}

type Exec func(ctx context.Context, tool *Tool, call ToolCall) ToolResult

type Middleware func(next Exec) Exec

func runTool(ctx context.Context, tool *Tool, call ToolCall) ToolResult {
	if tool.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, tool.Timeout)
		defer cancel()
	}
	value, err := tool.Run(ctx, call.Args)
	if err != nil {
		return errorResult(call, modelFacing(err))
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return errorResult(call, "The tool returned a value that could not be encoded.")
	}
	return ToolResult{CallID: call.ID, Name: call.Name, Content: raw}
}

func modelFacing(err error) string {
	var te ToolError
	switch {
	case errors.As(err, &te):
		return te.Message
	case errors.Is(err, context.DeadlineExceeded):
		return "The tool took too long and was stopped."
	case errors.Is(err, context.Canceled):
		return "The tool was cancelled."
	default:
		return "The tool failed. Try different arguments or another tool."
	}
}

func errorResult(call ToolCall, msg string) ToolResult {
	raw, _ := json.Marshal(map[string]string{"error": msg})
	return ToolResult{CallID: call.ID, Name: call.Name, Content: raw, IsError: true}
}

func Truncate(limit int) Middleware {
	return func(next Exec) Exec {
		return func(ctx context.Context, tool *Tool, call ToolCall) ToolResult {
			r := next(ctx, tool, call)
			if len(r.Content) <= limit {
				return r
			}
			raw, _ := json.Marshal(map[string]any{
				"truncated": true,
				"preview":   string(r.Content[:limit]),
				"hint":      "The result was too long. Ask a narrower question or pass a filter.",
			})
			r.Content = raw
			return r
		}
	}
}
