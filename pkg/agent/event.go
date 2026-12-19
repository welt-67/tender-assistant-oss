package agent

import (
	"encoding/json"
	"time"
)

type Kind string

const (
	TurnStart       Kind = "turn.start"
	UserMessage     Kind = "user.message"
	AssistantMsg    Kind = "assistant.message"
	ToolResultKind  Kind = "tool.result"
	ApprovalAsked   Kind = "approval.asked"
	ApprovalDecided Kind = "approval.decided"
	Compaction      Kind = "compaction.summary"
	TurnEnd         Kind = "turn.end"
)

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type ToolCall struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type ToolResult struct {
	CallID  string          `json:"call_id"`
	Name    string          `json:"name"`
	Content json.RawMessage `json:"content"`
	IsError bool            `json:"is_error,omitempty"`
}

type Message struct {
	Role       Role       `json:"role"`
	Text       string     `json:"text,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type Outcome string

const (
	Done           Outcome = "done"
	NeedsApproval  Outcome = "needs_approval"
	StepLimit      Outcome = "step_limit"
	DeadlineHit    Outcome = "deadline"
	BudgetExceeded Outcome = "budget_exceeded"
	Failed         Outcome = "failed"
	Cancelled      Outcome = "cancelled"
)

type Event struct {
	Seq      int64       `json:"seq"`
	Kind     Kind        `json:"kind"`
	Turn     int         `json:"turn"`
	At       time.Time   `json:"at"`
	Message  *Message    `json:"message,omitempty"`
	Call     *ToolCall   `json:"call,omitempty"`
	Result   *ToolResult `json:"result,omitempty"`
	Approved *bool       `json:"approved,omitempty"`
	Summary  string      `json:"summary,omitempty"`
	UpToSeq  int64       `json:"up_to_seq,omitempty"`
	Outcome  Outcome     `json:"outcome,omitempty"`
	Usage    *Usage      `json:"usage,omitempty"`
}

type Usage struct {
	Model     string  `json:"model,omitempty"`
	TokensIn  int     `json:"tokens_in"`
	TokensOut int     `json:"tokens_out"`
	CostCents float64 `json:"cost_cents"`
}
