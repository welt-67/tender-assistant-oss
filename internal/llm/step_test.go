package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/welt-67/tender-assistant/pkg/agent"
)

const streamedToolCall = `data: {"model":"gpt-x","choices":[{"delta":{"content":"Ich "}}]}

data: {"choices":[{"delta":{"content":"schaue."}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"list_tenders","arguments":"{\"due_"}}]}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"within_days\":7}"}}]}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":1,"id":"call_2","type":"function","function":{"name":"list_alerts","arguments":""}}]}}]}

data: {"choices":[],"usage":{"prompt_tokens":120,"completion_tokens":30}}

data: [DONE]
`

func TestOpenAIStepStreamsTextAndToolCalls(t *testing.T) {
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &sent)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, streamedToolCall)
	}))
	defer srv.Close()
	o := &OpenAICompatible{BaseURL: srv.URL, APIKey: "k", Model: "gpt-x"}
	var deltas []string
	req := agent.StepRequest{
		System:   []string{"sys"},
		Messages: []agent.Message{{Role: agent.RoleUser, Text: "Fristen?"}, {Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "a", Name: "x", Args: json.RawMessage(`{}`)}}}, {Role: agent.RoleTool, ToolCallID: "a", Text: "[]"}},
		Tools:    []agent.ToolSpec{{Name: "list_tenders", Parameters: json.RawMessage(`{"type":"object"}`)}},
	}
	res, err := o.Step(context.Background(), req, func(d string) { deltas = append(deltas, d) })
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "Ich schaue." || strings.Join(deltas, "") != "Ich schaue." {
		t.Fatalf("text %q deltas %v", res.Text, deltas)
	}
	if len(res.ToolCalls) != 2 || res.ToolCalls[0].ID != "call_1" || string(res.ToolCalls[0].Args) != `{"due_within_days":7}` || string(res.ToolCalls[1].Args) != `{}` {
		t.Fatalf("tool calls %+v", res.ToolCalls)
	}
	if res.Usage.TokensIn != 120 || res.Usage.TokensOut != 30 || res.Usage.Model != "gpt-x" {
		t.Fatalf("usage %+v", res.Usage)
	}
	msgs := sent["messages"].([]any)
	if len(msgs) != 4 || msgs[3].(map[string]any)["role"] != "tool" || msgs[2].(map[string]any)["tool_calls"] == nil {
		t.Fatalf("wire messages %v", msgs)
	}
	if sent["stream"] != true || sent["tools"] == nil {
		t.Fatalf("request %v", sent)
	}
}

func TestGatewayStepPricesAndDoesNotRetryAfterText(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hal\"}}]}\n\ndata: {broken\n")
	}))
	defer srv.Close()
	g := NewGateway(&OpenAICompatible{BaseURL: srv.URL, APIKey: "k", Model: "m"}, map[string]Price{"m": {InCents: 100, OutCents: 500}})
	if _, err := g.Step(context.Background(), "chat.step", agent.StepRequest{}, nil); err == nil {
		t.Fatal("broken stream accepted")
	}
	if calls != 1 {
		t.Fatalf("retried after streaming text: %d calls", calls)
	}
}

func TestMockStepPicksToolThenAnswers(t *testing.T) {
	tools := []agent.ToolSpec{{Name: "list_tenders"}, {Name: "set_tender_status"}}
	req := agent.StepRequest{
		System:   []string{"tender_id: 11111111-2222-3333-4444-555555555555"},
		Messages: []agent.Message{{Role: agent.RoleUser, Text: "Markiere als abgegeben"}},
		Tools:    tools,
	}
	res, err := Mock{}.Step(context.Background(), req, nil)
	if err != nil || len(res.ToolCalls) != 1 || res.ToolCalls[0].Name != "set_tender_status" || !strings.Contains(string(res.ToolCalls[0].Args), "11111111") {
		t.Fatalf("mock choice %+v %v", res, err)
	}
	req.Messages = append(req.Messages, agent.Message{Role: agent.RoleAssistant, ToolCalls: res.ToolCalls}, agent.Message{Role: agent.RoleTool, ToolCallID: res.ToolCalls[0].ID, Text: `{"status":"submitted"}`})
	res, _ = Mock{}.Step(context.Background(), req, nil)
	if !strings.Contains(res.Text, "submitted") {
		t.Fatalf("mock digest %q", res.Text)
	}
}
