package agent

import (
	"context"
	"errors"
	"sync"
	"time"
)

var (
	ErrBudget    = errors.New("agent: budget exceeded")
	ErrNoPending = errors.New("agent: no pending approval with this id")
)

type LiveKind string

const (
	LiveText      LiveKind = "text"
	LiveToolStart LiveKind = "tool_start"
	LiveToolEnd   LiveKind = "tool_end"
	LiveEvent     LiveKind = "event"
)

type Live struct {
	Kind  LiveKind
	Text  string
	Tool  string
	OK    bool
	Event *Event
}

type Sink func(Live)

type Config struct {
	Model        Model
	Tools        []*Tool
	System       []string
	MaxSteps     int
	Deadline     time.Duration
	BeforeStep   func(ctx context.Context) error
	Middleware   []Middleware
	Summarizer   Summarizer
	CompactAfter int
	KeepRecent   int
	Now          func() time.Time
}

type Agent struct {
	cfg   Config
	log   Log
	sink  Sink
	tools map[string]*Tool
	specs []ToolSpec
	exec  Exec
}

func New(cfg Config, log Log, sink Sink) *Agent {
	if cfg.MaxSteps == 0 {
		cfg.MaxSteps = 6
	}
	if cfg.Deadline == 0 {
		cfg.Deadline = 90 * time.Second
	}
	if cfg.CompactAfter == 0 {
		cfg.CompactAfter = 40
	}
	if cfg.KeepRecent == 0 {
		cfg.KeepRecent = 30
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if sink == nil {
		sink = func(Live) {}
	}
	a := &Agent{cfg: cfg, log: log, sink: sink, tools: map[string]*Tool{}}
	for _, t := range cfg.Tools {
		a.tools[t.Name] = t
		a.specs = append(a.specs, t.ToolSpec)
	}
	a.exec = runTool
	for i := len(cfg.Middleware) - 1; i >= 0; i-- {
		a.exec = cfg.Middleware[i](a.exec)
	}
	return a
}

func (a *Agent) Send(ctx context.Context, text string) (Outcome, error) {
	events, err := a.log.Load(ctx)
	if err != nil {
		return Failed, err
	}
	turn := lastTurn(events)
	if p := pendingApproval(events); p != nil {
		if err := a.decline(ctx, turn, *p, "The user did not confirm this action and wrote a new message instead."); err != nil {
			return Failed, err
		}
		events, err = a.log.Load(ctx)
		if err != nil {
			return Failed, err
		}
	}
	for _, c := range unanswered(events) {
		if err := a.append(ctx, &Event{Kind: ToolResultKind, Turn: turn, Result: ptr(errorResult(c, "This call was interrupted before it finished."))}); err != nil {
			return Failed, err
		}
	}
	turn++
	if err := a.append(ctx,
		&Event{Kind: TurnStart, Turn: turn},
		&Event{Kind: UserMessage, Turn: turn, Message: &Message{Role: RoleUser, Text: text}},
	); err != nil {
		return Failed, err
	}
	return a.loop(ctx, turn)
}

func (a *Agent) Pending(ctx context.Context) (*ToolCall, error) {
	events, err := a.log.Load(ctx)
	if err != nil {
		return nil, err
	}
	return pendingApproval(events), nil
}

func (a *Agent) Decide(ctx context.Context, callID string, approved bool) (Outcome, error) {
	events, err := a.log.Load(ctx)
	if err != nil {
		return Failed, err
	}
	p := pendingApproval(events)
	if p == nil || p.ID != callID {
		return Failed, ErrNoPending
	}
	turn := lastTurn(events)
	if !approved {
		if err := a.decline(ctx, turn, *p, "The user declined this action."); err != nil {
			return Failed, err
		}
		return a.loop(ctx, turn)
	}
	yes := true
	if err := a.append(ctx, &Event{Kind: ApprovalDecided, Turn: turn, Call: p, Approved: &yes}); err != nil {
		return Failed, err
	}
	r := errorResult(*p, "There is no tool with this name.")
	if tool, ok := a.tools[p.Name]; ok {
		r = a.call(ctx, tool, *p)
	}
	if err := a.append(ctx, &Event{Kind: ToolResultKind, Turn: turn, Result: &r}); err != nil {
		return Failed, err
	}
	return a.loop(ctx, turn)
}

func (a *Agent) decline(ctx context.Context, turn int, c ToolCall, why string) error {
	no := false
	return a.append(ctx,
		&Event{Kind: ApprovalDecided, Turn: turn, Call: &c, Approved: &no},
		&Event{Kind: ToolResultKind, Turn: turn, Result: ptr(errorResult(c, why))},
	)
}

func (a *Agent) loop(parent context.Context, turn int) (Outcome, error) {
	ctx, cancel := context.WithTimeout(parent, a.cfg.Deadline)
	defer cancel()
	steps := 0
	for {
		events, err := a.log.Load(ctx)
		if err != nil {
			return a.end(parent, turn, Failed, err)
		}
		if calls := unanswered(events); len(calls) > 0 {
			paused, err := a.settle(ctx, turn, calls)
			if err != nil {
				return a.end(parent, turn, Failed, err)
			}
			if paused {
				return NeedsApproval, nil
			}
			continue
		}
		if steps >= a.cfg.MaxSteps {
			return a.end(parent, turn, StepLimit, nil)
		}
		if a.cfg.BeforeStep != nil {
			if err := a.cfg.BeforeStep(ctx); err != nil {
				if errors.Is(err, ErrBudget) {
					return a.end(parent, turn, BudgetExceeded, nil)
				}
				return a.end(parent, turn, Failed, err)
			}
		}
		events = a.compact(ctx, turn, events)
		steps++
		res, err := a.cfg.Model.Step(ctx, StepRequest{System: a.cfg.System, Messages: History(events), Tools: a.specs}, func(d string) {
			a.sink(Live{Kind: LiveText, Text: d})
		})
		if err != nil {
			switch {
			case errors.Is(parent.Err(), context.Canceled):
				return a.end(parent, turn, Cancelled, nil)
			case errors.Is(ctx.Err(), context.DeadlineExceeded):
				return a.end(parent, turn, DeadlineHit, nil)
			default:
				return a.end(parent, turn, Failed, err)
			}
		}
		msg := &Message{Role: RoleAssistant, Text: res.Text, ToolCalls: res.ToolCalls}
		usage := res.Usage
		if err := a.append(ctx, &Event{Kind: AssistantMsg, Turn: turn, Message: msg, Usage: &usage}); err != nil {
			return a.end(parent, turn, Failed, err)
		}
		if len(res.ToolCalls) == 0 {
			return a.end(parent, turn, Done, nil)
		}
	}
}

func (a *Agent) settle(ctx context.Context, turn int, calls []ToolCall) (bool, error) {
	results := make([]ToolResult, len(calls))
	ran := make([]bool, len(calls))
	var wg sync.WaitGroup
	for i, c := range calls {
		tool, ok := a.tools[c.Name]
		switch {
		case !ok:
			results[i], ran[i] = errorResult(c, "There is no tool with this name."), true
		case !tool.Mutates:
			ran[i] = true
			wg.Add(1)
			go func() {
				defer wg.Done()
				results[i] = a.call(ctx, tool, c)
			}()
		}
	}
	wg.Wait()
	for i := range calls {
		if ran[i] {
			if err := a.append(ctx, &Event{Kind: ToolResultKind, Turn: turn, Result: &results[i]}); err != nil {
				return false, err
			}
		}
	}
	for i, c := range calls {
		if !ran[i] {
			return true, a.append(ctx, &Event{Kind: ApprovalAsked, Turn: turn, Call: &c})
		}
	}
	return false, nil
}

func (a *Agent) call(ctx context.Context, tool *Tool, c ToolCall) ToolResult {
	a.sink(Live{Kind: LiveToolStart, Tool: c.Name})
	r := a.exec(ctx, tool, c)
	a.sink(Live{Kind: LiveToolEnd, Tool: c.Name, OK: !r.IsError})
	return r
}

func (a *Agent) compact(ctx context.Context, turn int, events []Event) []Event {
	if a.cfg.Summarizer == nil || len(History(events)) <= a.cfg.CompactAfter {
		return events
	}
	cut := compactCut(events, a.cfg.KeepRecent)
	if cut == 0 {
		return events
	}
	summary, err := a.cfg.Summarizer.Summarize(ctx, History(eventsUpTo(events, cut)))
	if err != nil || summary == "" {
		return events
	}
	if err := a.append(ctx, &Event{Kind: Compaction, Turn: turn, Summary: summary, UpToSeq: cut}); err != nil {
		return events
	}
	if fresh, err := a.log.Load(ctx); err == nil {
		return fresh
	}
	return events
}

func compactCut(events []Event, keep int) int64 {
	var msgs []int
	for i, e := range events {
		if e.Kind == UserMessage || e.Kind == AssistantMsg || e.Kind == ToolResultKind {
			msgs = append(msgs, i)
		}
	}
	if len(msgs) <= keep {
		return 0
	}
	for j := len(msgs) - keep; j > 0; j-- {
		if i := msgs[j]; events[i].Kind == UserMessage {
			return events[i-1].Seq
		}
	}
	return 0
}

func eventsUpTo(events []Event, seq int64) []Event {
	return events[:indexAfterSeq(events, seq)]
}

func (a *Agent) end(ctx context.Context, turn int, o Outcome, cause error) (Outcome, error) {
	if err := a.append(ctx, &Event{Kind: TurnEnd, Turn: turn, Outcome: o}); err != nil && cause == nil {
		cause = err
	}
	return o, cause
}

func (a *Agent) append(ctx context.Context, events ...*Event) error {
	for _, e := range events {
		e.At = a.cfg.Now()
	}
	if err := a.log.Append(context.WithoutCancel(ctx), events...); err != nil {
		return err
	}
	for _, e := range events {
		a.sink(Live{Kind: LiveEvent, Event: e})
	}
	return nil
}

func ptr[T any](v T) *T { return &v }
