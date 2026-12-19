package httpapi

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/db"
	"github.com/welt-67/tender-assistant/internal/llm"
	"github.com/welt-67/tender-assistant/internal/signals"
	"github.com/welt-67/tender-assistant/pkg/agent"
)

//go:embed prompts/chat_system.v1.txt
var chatSystemPrompt string

const (
	chatTask          = "chat.step"
	chatPromptVersion = "chat_system.v1"
)

type chatThread struct {
	id       uuid.UUID
	tenderID *uuid.UUID
	title    string
}

func (s *Server) ListChatThreads(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	out := []api.ChatThread{}
	err := s.tenant(r, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT id, title, tender_id, updated_at FROM chat_threads
			WHERE user_subject = $1 ORDER BY updated_at DESC LIMIT 100`, p.Subject)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (api.ChatThread, error) {
			var t api.ChatThread
			return t, row.Scan(&t.Id, &t.Title, &t.TenderId, &t.UpdatedAt)
		})
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) CreateChatThread(w http.ResponseWriter, r *http.Request) {
	var in api.ChatThreadInput
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "error.bad_request", nil)
		return
	}
	p := principal(r)
	var t api.ChatThread
	err := s.tenant(r, func(tx pgx.Tx) error {
		if in.TenderId != nil {
			if _, err := s.loadTender(r.Context(), tx, *in.TenderId); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(r.Context(), `INSERT INTO chat_threads (tenant_id, user_subject, tender_id) VALUES ($1, $2, $3)
			RETURNING id, title, tender_id, updated_at`, p.TenantID, p.Subject, in.TenderId).Scan(&t.Id, &t.Title, &t.TenderId, &t.UpdatedAt); err != nil {
			return err
		}
		return emit(r, tx, "chat.thread", "chat:"+t.Id.String(), signals.Signal{TenderID: in.TenderId, Data: map[string]any{"op": "created"}})
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) GetChatThread(w http.ResponseWriter, r *http.Request, id api.ThreadId) {
	p := principal(r)
	var d api.ChatThreadDetail
	err := s.tenant(r, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `SELECT id, title, tender_id, updated_at FROM chat_threads WHERE id = $1 AND user_subject = $2`,
			id, p.Subject).Scan(&d.Thread.Id, &d.Thread.Title, &d.Thread.TenderId, &d.Thread.UpdatedAt)
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	events, err := s.chatLog(p.TenantID, id).Load(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	d.Messages, d.Pending = transcript(events)
	writeJSON(w, http.StatusOK, d)
}

func transcript(events []agent.Event) ([]api.ChatMessage, *api.ChatPending) {
	msgs := []api.ChatMessage{}
	results := map[string]bool{}
	for _, e := range events {
		if e.Kind == agent.ToolResultKind {
			results[e.Result.CallID] = !e.Result.IsError
		}
	}
	var steps []api.ChatToolStep
	for _, e := range events {
		switch e.Kind {
		case agent.UserMessage:
			msgs = append(msgs, api.ChatMessage{Role: api.User, Text: e.Message.Text})
			steps = nil
		case agent.AssistantMsg:
			for _, c := range e.Message.ToolCalls {
				steps = append(steps, api.ChatToolStep{Tool: c.Name, Ok: results[c.ID]})
			}
			if e.Message.Text != "" && len(e.Message.ToolCalls) == 0 {
				m := api.ChatMessage{Role: api.Assistant, Text: e.Message.Text}
				if len(steps) > 0 {
					m.Tools = &steps
				}
				msgs = append(msgs, m)
				steps = nil
			}
		}
	}
	var pending *api.ChatPending
	asked := map[string]agent.ToolCall{}
	for _, e := range events {
		switch e.Kind {
		case agent.ApprovalAsked:
			asked[e.Call.ID] = *e.Call
		case agent.ApprovalDecided:
			delete(asked, e.Call.ID)
		}
	}
	for _, c := range asked {
		args := map[string]any{}
		_ = json.Unmarshal(c.Args, &args)
		pending = &api.ChatPending{CallId: c.ID, Tool: c.Name, Args: args}
	}
	return msgs, pending
}

func (s *Server) DeleteChatThread(w http.ResponseWriter, r *http.Request, id api.ThreadId) {
	p := principal(r)
	err := s.tenant(r, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `DELETE FROM chat_threads WHERE id = $1 AND user_subject = $2`, id, p.Subject)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errNotFound
		}
		return emit(r, tx, "chat.thread", "chat:"+id.String(), signals.Signal{Data: map[string]any{"op": "deleted"}})
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) SendChatMessage(w http.ResponseWriter, r *http.Request, id api.ThreadId) {
	var in api.ChatMessageInput
	text := ""
	if err := decode(r, &in); err == nil {
		text = strings.TrimSpace(in.Text)
	}
	if text == "" || utf8.RuneCountInString(text) > 4000 {
		writeErr(w, http.StatusBadRequest, "error.bad_request", nil)
		return
	}
	s.chatTurn(w, r, id, text, func(a *agent.Agent, ctx context.Context) (agent.Outcome, error) {
		return a.Send(ctx, text)
	})
}

func (s *Server) DecideChatApproval(w http.ResponseWriter, r *http.Request, id api.ThreadId, callID string) {
	var in api.ChatApprovalInput
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "error.bad_request", nil)
		return
	}
	s.chatTurn(w, r, id, "", func(a *agent.Agent, ctx context.Context) (agent.Outcome, error) {
		return a.Decide(ctx, callID, in.Approve)
	})
}

func (s *Server) chatTurn(w http.ResponseWriter, r *http.Request, id uuid.UUID, userText string, run func(*agent.Agent, context.Context) (agent.Outcome, error)) {
	if s.Gateway == nil || !s.Gateway.CanStep() {
		writeErr(w, http.StatusServiceUnavailable, "error.chat_unavailable", nil)
		return
	}
	p := principal(r)
	var th chatThread
	err := s.tenant(r, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `SELECT id, tender_id, title FROM chat_threads WHERE id = $1 AND user_subject = $2`, id, p.Subject).
			Scan(&th.id, &th.tenderID, &th.title)
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	if userText == "" {
		events, err := s.chatLog(p.TenantID, id).Load(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		if _, pending := transcript(events); pending == nil {
			writeErr(w, http.StatusConflict, "error.chat_no_pending", nil)
			return
		}
	}

	sse, ok := newSSE(w)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "error.internal", nil)
		return
	}
	a := agent.New(agent.Config{
		Model:      chatModel{gw: s.Gateway, store: s.Store, tenant: p.TenantID, tender: th.tenderID},
		Tools:      s.chatTools(p, th.tenderID),
		System:     []string{chatSystemPrompt, chatScope(th.tenderID, time.Now())},
		Middleware: []agent.Middleware{chatToolSignals(s.Store, p.TenantID, th.tenderID, th.id), agent.Truncate(8 << 10)},
		Summarizer: chatSummarizer{gw: s.Gateway, store: s.Store, tenant: p.TenantID},
		BeforeStep: func(ctx context.Context) error {
			err := s.Store.Tenant(ctx, p.TenantID, func(tx pgx.Tx) error { return s.Gateway.CheckBudget(ctx, tx, p.TenantID) })
			if errors.Is(err, llm.ErrBudgetExceeded) {
				return agent.ErrBudget
			}
			return err
		},
	}, s.chatLog(p.TenantID, id), sse.live)

	ctx, span := agentTracer.Start(signals.Begin(r.Context()), "agent.turn")
	outcome, err := run(a, ctx)
	span.SetAttributes(attribute.String("agent.outcome", string(outcome)))
	span.End()
	if errors.Is(err, agent.ErrNoPending) {
		sse.send("error", map[string]string{"code": "error.chat_no_pending"})
		return
	}
	if err != nil {
		slog.ErrorContext(ctx, "chat turn failed", "error", err)
		sse.send("error", map[string]string{"code": "error.chat_failed"})
		return
	}
	if userText != "" && th.title == "" {
		_ = s.Store.Tenant(context.WithoutCancel(r.Context()), p.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(r.Context(), `UPDATE chat_threads SET title = $2 WHERE id = $1`, id, chatTitle(userText))
			return err
		})
	}
	sse.send("done", map[string]string{"outcome": string(outcome)})
}

func chatTitle(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) <= 60 {
		return text
	}
	r := []rune(text)
	return strings.TrimSpace(string(r[:60])) + "…"
}

func chatScope(tenderID *uuid.UUID, now time.Time) string {
	scope := fmt.Sprintf("today: %s", now.Format("2006-01-02 (Monday)"))
	if tenderID != nil {
		scope += fmt.Sprintf("\nThe user is looking at one tender. Use it when they say \"this tender\" or name none.\ntender_id: %s", tenderID)
	}
	return scope
}

type sseWriter struct {
	mu sync.Mutex
	w  http.ResponseWriter
	f  http.Flusher
}

func newSSE(w http.ResponseWriter) (*sseWriter, bool) {
	f, ok := w.(http.Flusher)
	if !ok {
		return nil, false
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	f.Flush()
	return &sseWriter{w: w, f: f}, true
}

func (s *sseWriter) send(event string, data any) {
	b, _ := json.Marshal(data)
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, b)
	s.f.Flush()
}

func (s *sseWriter) live(l agent.Live) {
	switch l.Kind {
	case agent.LiveText:
		s.send("text", map[string]string{"text": l.Text})
	case agent.LiveToolStart:
		s.send("tool_start", map[string]string{"tool": l.Tool})
	case agent.LiveToolEnd:
		s.send("tool_end", map[string]any{"tool": l.Tool, "ok": l.OK})
	case agent.LiveEvent:
		if l.Event.Kind == agent.ApprovalAsked {
			args := map[string]any{}
			_ = json.Unmarshal(l.Event.Call.Args, &args)
			s.send("approval", map[string]any{"callId": l.Event.Call.ID, "tool": l.Event.Call.Name, "args": args})
		}
	}
}

type chatModel struct {
	gw     *llm.Gateway
	store  *db.Store
	tenant uuid.UUID
	tender *uuid.UUID
}

func (m chatModel) Step(ctx context.Context, req agent.StepRequest, onText func(string)) (agent.StepResult, error) {
	start := time.Now()
	res, stepErr := m.gw.Step(ctx, chatTask, req, onText)
	err := m.store.Tenant(context.WithoutCancel(ctx), m.tenant, func(tx pgx.Tx) error {
		return m.gw.Record(ctx, tx, m.tenant, m.tender, chatTask, chatPromptVersion, res.Usage, time.Since(start), stepErr)
	})
	if stepErr != nil {
		return res, stepErr
	}
	return res, err
}

type chatSummarizer struct {
	gw     *llm.Gateway
	store  *db.Store
	tenant uuid.UUID
}

func (c chatSummarizer) Summarize(ctx context.Context, history []agent.Message) (string, error) {
	var b strings.Builder
	for _, m := range history {
		fmt.Fprintf(&b, "%s: %s\n", m.Role, m.Text)
	}
	var out string
	err := c.store.Tenant(ctx, c.tenant, func(tx pgx.Tx) error {
		res, err := c.gw.Call(ctx, tx, c.tenant, nil, llm.Request{Task: "chat_summary", PromptVersion: "chat_summary.v1",
			System: "Summarize this conversation between a bid-preparation assistant and its user in at most 12 short lines. Keep tender names, ids, dates, open questions and decisions. Same language as the conversation.",
			Input:  b.String()})
		out = res.Output
		return err
	})
	return out, err
}

type chatLog struct {
	store  *db.Store
	tenant uuid.UUID
	thread uuid.UUID
}

func (s *Server) chatLog(tenant, thread uuid.UUID) chatLog {
	return chatLog{store: s.Store, tenant: tenant, thread: thread}
}

func (l chatLog) Append(ctx context.Context, events ...*agent.Event) error {
	return l.store.Tenant(ctx, l.tenant, func(tx pgx.Tx) error {
		var seq int64
		if err := tx.QueryRow(ctx, `SELECT 0 FROM chat_threads WHERE id = $1 FOR UPDATE`, l.thread).Scan(&seq); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(seq), 0) FROM chat_events WHERE thread_id = $1`, l.thread).Scan(&seq); err != nil {
			return err
		}
		for _, e := range events {
			seq++
			e.Seq = seq
			body, err := json.Marshal(e)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO chat_events (tenant_id, thread_id, seq, kind, turn, at, body) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
				l.tenant, l.thread, e.Seq, string(e.Kind), e.Turn, e.At, body); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE chat_threads SET updated_at = now() WHERE id = $1`, l.thread)
		return err
	})
}

func (l chatLog) Load(ctx context.Context) ([]agent.Event, error) {
	var out []agent.Event
	err := l.store.Tenant(ctx, l.tenant, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT body FROM chat_events WHERE thread_id = $1 ORDER BY seq`, l.thread)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (agent.Event, error) {
			var e agent.Event
			var raw []byte
			if err := row.Scan(&raw); err != nil {
				return e, err
			}
			return e, json.Unmarshal(raw, &e)
		})
		return err
	})
	return out, err
}
