package agent

import (
	"context"
	"sync"
)

type Log interface {
	Append(ctx context.Context, events ...*Event) error
	Load(ctx context.Context) ([]Event, error)
}

type MemoryLog struct {
	mu     sync.Mutex
	events []Event
}

func (m *MemoryLog) Append(_ context.Context, events ...*Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range events {
		e.Seq = int64(len(m.events) + 1)
		m.events = append(m.events, *e)
	}
	return nil
}

func (m *MemoryLog) Load(context.Context) ([]Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Event(nil), m.events...), nil
}

func History(events []Event) []Message {
	start := 0
	var summary string
	for _, e := range events {
		if e.Kind == Compaction {
			summary = e.Summary
			start = indexAfterSeq(events, e.UpToSeq)
		}
	}
	var out []Message
	if summary != "" {
		out = append(out, Message{Role: RoleUser, Text: summaryPrefix + summary})
	}
	for _, e := range events[start:] {
		switch e.Kind {
		case UserMessage, AssistantMsg:
			out = append(out, *e.Message)
		case ToolResultKind:
			out = append(out, Message{Role: RoleTool, ToolCallID: e.Result.CallID, Text: string(e.Result.Content)})
		}
	}
	return out
}

const summaryPrefix = "Summary of the earlier conversation:\n"

func indexAfterSeq(events []Event, seq int64) int {
	for i, e := range events {
		if e.Seq > seq {
			return i
		}
	}
	return len(events)
}

func pendingApproval(events []Event) *ToolCall {
	asked := map[string]*ToolCall{}
	var order []string
	for _, e := range events {
		switch e.Kind {
		case ApprovalAsked:
			c := *e.Call
			asked[c.ID] = &c
			order = append(order, c.ID)
		case ApprovalDecided:
			delete(asked, e.Call.ID)
		}
	}
	for i := len(order) - 1; i >= 0; i-- {
		if c, ok := asked[order[i]]; ok {
			return c
		}
	}
	return nil
}

func unanswered(events []Event) []ToolCall {
	answered := map[string]bool{}
	for _, e := range events {
		if e.Kind == ToolResultKind {
			answered[e.Result.CallID] = true
		}
	}
	var out []ToolCall
	for _, e := range events {
		if e.Kind == AssistantMsg {
			for _, c := range e.Message.ToolCalls {
				if !answered[c.ID] {
					out = append(out, c)
				}
			}
		}
	}
	return out
}

func lastTurn(events []Event) int {
	t := 0
	for _, e := range events {
		if e.Turn > t {
			t = e.Turn
		}
	}
	return t
}
