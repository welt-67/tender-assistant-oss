package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type scripted struct {
	steps []func(req StepRequest) (StepResult, error)
	seen  []StepRequest
}

func (s *scripted) Step(ctx context.Context, req StepRequest, onText func(string)) (StepResult, error) {
	s.seen = append(s.seen, req)
	if len(s.steps) == 0 {
		return StepResult{Text: "fertig"}, nil
	}
	next := s.steps[0]
	s.steps = s.steps[1:]
	r, err := next(req)
	if err == nil && r.Text != "" {
		onText(r.Text)
	}
	return r, err
}

func reply(text string) func(StepRequest) (StepResult, error) {
	return func(StepRequest) (StepResult, error) { return StepResult{Text: text}, nil }
}

func calls(cs ...ToolCall) func(StepRequest) (StepResult, error) {
	return func(StepRequest) (StepResult, error) { return StepResult{ToolCalls: cs}, nil }
}

func call(id, name, args string) ToolCall {
	return ToolCall{ID: id, Name: name, Args: json.RawMessage(args)}
}

func readTool(name string, out any) *Tool {
	return &Tool{
		ToolSpec: ToolSpec{Name: name, Parameters: json.RawMessage(`{"type":"object"}`)},
		Run:      func(context.Context, json.RawMessage) (any, error) { return out, nil },
	}
}

func kinds(t *testing.T, log *MemoryLog) []Kind {
	t.Helper()
	ev, _ := log.Load(context.Background())
	var out []Kind
	for _, e := range ev {
		out = append(out, e.Kind)
	}
	return out
}

func TestToolCallThenAnswer(t *testing.T) {
	m := &scripted{steps: []func(StepRequest) (StepResult, error){
		calls(call("c1", "list_tenders", `{}`)),
		reply("Zwei Abgaben diese Woche."),
	}}
	log := &MemoryLog{}
	var text strings.Builder
	var started []string
	a := New(Config{Model: m, Tools: []*Tool{readTool("list_tenders", []string{"A", "B"})}}, log, func(l Live) {
		switch l.Kind {
		case LiveText:
			text.WriteString(l.Text)
		case LiveToolStart:
			started = append(started, l.Tool)
		}
	})
	o, err := a.Send(context.Background(), "Welche Abgaben?")
	if err != nil || o != Done {
		t.Fatalf("outcome %v %v", o, err)
	}
	if text.String() != "Zwei Abgaben diese Woche." || len(started) != 1 {
		t.Fatalf("live text %q tools %v", text.String(), started)
	}
	last := m.seen[1].Messages
	if got := last[len(last)-1]; got.Role != RoleTool || got.ToolCallID != "c1" || got.Text != `["A","B"]` {
		t.Fatalf("tool result not in history: %+v", got)
	}
	want := []Kind{TurnStart, UserMessage, AssistantMsg, ToolResultKind, AssistantMsg, TurnEnd}
	if got := kinds(t, log); !equal(got, want) {
		t.Fatalf("events %v", got)
	}
}

func TestStepLimit(t *testing.T) {
	loop := calls(call("x", "list_tenders", `{}`))
	m := &scripted{steps: []func(StepRequest) (StepResult, error){loop, loop, loop, loop}}
	a := New(Config{Model: m, MaxSteps: 2, Tools: []*Tool{readTool("list_tenders", 1)}}, &MemoryLog{}, nil)
	o, _ := a.Send(context.Background(), "hi")
	if o != StepLimit || len(m.seen) != 2 {
		t.Fatalf("outcome %v after %d steps", o, len(m.seen))
	}
}

func TestBudgetStopsBeforeModel(t *testing.T) {
	m := &scripted{}
	a := New(Config{Model: m, BeforeStep: func(context.Context) error { return ErrBudget }}, &MemoryLog{}, nil)
	o, err := a.Send(context.Background(), "hi")
	if o != BudgetExceeded || err != nil || len(m.seen) != 0 {
		t.Fatalf("outcome %v %v steps %d", o, err, len(m.seen))
	}
}

func TestDeadline(t *testing.T) {
	m := &blocking{}
	a := New(Config{Model: m, Deadline: 20 * time.Millisecond}, &MemoryLog{}, nil)
	o, _ := a.Send(context.Background(), "hi")
	if o != DeadlineHit {
		t.Fatalf("outcome %v", o)
	}
}

type blocking struct{}

func (blocking) Step(ctx context.Context, _ StepRequest, _ func(string)) (StepResult, error) {
	<-ctx.Done()
	return StepResult{}, ctx.Err()
}

func TestCancelledByCaller(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(10 * time.Millisecond); cancel() }()
	o, _ := New(Config{Model: blocking{}}, &MemoryLog{}, nil).Send(ctx, "hi")
	if o != Cancelled {
		t.Fatalf("outcome %v", o)
	}
}

func TestReadToolsRunInParallel(t *testing.T) {
	var running, peak atomic.Int32
	slow := func(context.Context, json.RawMessage) (any, error) {
		n := running.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		running.Add(-1)
		return "ok", nil
	}
	tools := []*Tool{
		{ToolSpec: ToolSpec{Name: "a"}, Run: slow},
		{ToolSpec: ToolSpec{Name: "b"}, Run: slow},
	}
	m := &scripted{steps: []func(StepRequest) (StepResult, error){calls(call("1", "a", `{}`), call("2", "b", `{}`))}}
	if o, _ := New(Config{Model: m, Tools: tools}, &MemoryLog{}, nil).Send(context.Background(), "x"); o != Done {
		t.Fatalf("outcome %v", o)
	}
	if peak.Load() != 2 {
		t.Fatalf("peak concurrency %d", peak.Load())
	}
}

func mutating(ran *int) *Tool {
	return &Tool{
		ToolSpec: ToolSpec{Name: "set_tender_status"},
		Mutates:  true,
		Run: func(context.Context, json.RawMessage) (any, error) {
			*ran++
			return map[string]string{"status": "submitted"}, nil
		},
	}
}

func TestMutatingToolWaitsForApproval(t *testing.T) {
	ran := 0
	m := &scripted{steps: []func(StepRequest) (StepResult, error){
		calls(call("m1", "set_tender_status", `{"status":"submitted"}`)),
		reply("Erledigt."),
	}}
	log := &MemoryLog{}
	a := New(Config{Model: m, Tools: []*Tool{mutating(&ran)}}, log, nil)
	o, err := a.Send(context.Background(), "Markiere als abgegeben")
	if o != NeedsApproval || err != nil || ran != 0 {
		t.Fatalf("outcome %v err %v ran %d", o, err, ran)
	}
	p, _ := a.Pending(context.Background())
	if p == nil || p.ID != "m1" {
		t.Fatalf("pending %+v", p)
	}
	if _, err := a.Decide(context.Background(), "other", true); !errors.Is(err, ErrNoPending) {
		t.Fatalf("wrong id accepted: %v", err)
	}
	o, err = a.Decide(context.Background(), "m1", true)
	if o != Done || err != nil || ran != 1 {
		t.Fatalf("after approval %v %v ran %d", o, err, ran)
	}
	if p, _ := a.Pending(context.Background()); p != nil {
		t.Fatalf("still pending")
	}
}

func TestRejectedApprovalGoesBackToModel(t *testing.T) {
	ran := 0
	m := &scripted{steps: []func(StepRequest) (StepResult, error){
		calls(call("m1", "set_tender_status", `{}`)),
		reply("Ok, nicht geändert."),
	}}
	a := New(Config{Model: m, Tools: []*Tool{mutating(&ran)}}, &MemoryLog{}, nil)
	a.Send(context.Background(), "x")
	o, _ := a.Decide(context.Background(), "m1", false)
	if o != Done || ran != 0 {
		t.Fatalf("outcome %v ran %d", o, ran)
	}
	last := m.seen[1].Messages
	if got := last[len(last)-1]; !strings.Contains(got.Text, "declined") {
		t.Fatalf("model did not see the decline: %+v", got)
	}
}

func TestNewMessageDeclinesPendingApproval(t *testing.T) {
	ran := 0
	m := &scripted{steps: []func(StepRequest) (StepResult, error){
		calls(call("m1", "set_tender_status", `{}`)),
		reply("Gut."),
	}}
	a := New(Config{Model: m, Tools: []*Tool{mutating(&ran)}}, &MemoryLog{}, nil)
	a.Send(context.Background(), "x")
	o, err := a.Send(context.Background(), "Doch nicht, zeig mir die Fristen")
	if o != Done || err != nil || ran != 0 {
		t.Fatalf("outcome %v %v ran %d", o, err, ran)
	}
	if p, _ := a.Pending(context.Background()); p != nil {
		t.Fatalf("still pending")
	}
}

func TestToolErrorsAreAuthored(t *testing.T) {
	tools := []*Tool{
		{ToolSpec: ToolSpec{Name: "refuses"}, Run: func(context.Context, json.RawMessage) (any, error) {
			return nil, Refuse("Ausschreibung %s nicht gefunden.", "42")
		}},
		{ToolSpec: ToolSpec{Name: "crashes"}, Run: func(context.Context, json.RawMessage) (any, error) {
			return nil, errors.New("pq: relation secret_table does not exist")
		}},
	}
	m := &scripted{steps: []func(StepRequest) (StepResult, error){
		calls(call("1", "refuses", `{}`), call("2", "crashes", `{}`), call("3", "missing", `{}`)),
	}}
	a := New(Config{Model: m, Tools: tools}, &MemoryLog{}, nil)
	a.Send(context.Background(), "x")
	h := m.seen[1].Messages
	got := []string{h[len(h)-3].Text, h[len(h)-2].Text, h[len(h)-1].Text}
	if !strings.Contains(got[0], "42 nicht gefunden") || strings.Contains(got[1], "secret_table") || !strings.Contains(got[2], "no tool") {
		t.Fatalf("tool errors %v", got)
	}
}

func TestTruncateMiddleware(t *testing.T) {
	big := strings.Repeat("x", 500)
	m := &scripted{steps: []func(StepRequest) (StepResult, error){calls(call("1", "big", `{}`))}}
	a := New(Config{Model: m, Tools: []*Tool{readTool("big", big)}, Middleware: []Middleware{Truncate(100)}}, &MemoryLog{}, nil)
	a.Send(context.Background(), "x")
	h := m.seen[1].Messages
	if got := h[len(h)-1].Text; !strings.Contains(got, `"truncated":true`) || len(got) > 300 {
		t.Fatalf("not truncated: %d bytes", len(got))
	}
}

func TestInterruptedCallsAreRepaired(t *testing.T) {
	log := &MemoryLog{}
	ctx := context.Background()
	log.Append(ctx,
		&Event{Kind: TurnStart, Turn: 1},
		&Event{Kind: UserMessage, Turn: 1, Message: &Message{Role: RoleUser, Text: "a"}},
		&Event{Kind: AssistantMsg, Turn: 1, Message: &Message{Role: RoleAssistant, ToolCalls: []ToolCall{call("lost", "list_tenders", `{}`)}}},
	)
	m := &scripted{}
	New(Config{Model: m, Tools: []*Tool{readTool("list_tenders", 1)}}, log, nil).Send(ctx, "b")
	h := m.seen[0].Messages
	if h[2].Role != RoleTool || !strings.Contains(h[2].Text, "interrupted") || h[3].Text != "b" {
		t.Fatalf("history %+v", h)
	}
}

type fixedSummary struct{ got []Message }

func (f *fixedSummary) Summarize(_ context.Context, h []Message) (string, error) {
	f.got = h
	return "Nutzer fragte nach Fristen.", nil
}

func TestCompaction(t *testing.T) {
	log := &MemoryLog{}
	sum := &fixedSummary{}
	m := &scripted{}
	a := New(Config{Model: m, Summarizer: sum, CompactAfter: 6, KeepRecent: 3}, log, nil)
	for i := 0; i < 5; i++ {
		a.Send(context.Background(), "frage")
	}
	if len(sum.got) == 0 {
		t.Fatalf("never compacted")
	}
	h := m.seen[len(m.seen)-1].Messages
	if !strings.Contains(h[0].Text, "Nutzer fragte nach Fristen.") || len(h) > 6 {
		t.Fatalf("history after compaction %d msgs: %+v", len(h), h)
	}
	if h[len(h)-1].Text != "frage" {
		t.Fatalf("latest user message lost")
	}
}

func equal(a, b []Kind) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
