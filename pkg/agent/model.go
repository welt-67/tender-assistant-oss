package agent

import "context"

type StepRequest struct {
	System   []string
	Messages []Message
	Tools    []ToolSpec
}

type StepResult struct {
	Text      string
	ToolCalls []ToolCall
	Usage     Usage
}

type Model interface {
	Step(ctx context.Context, req StepRequest, onText func(delta string)) (StepResult, error)
}

type Summarizer interface {
	Summarize(ctx context.Context, history []Message) (string, error)
}
