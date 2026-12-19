package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/welt-67/tender-assistant/pkg/agent"
)

type wireToolCall struct {
	Index    int    `json:"index"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func wireMessages(req agent.StepRequest) []map[string]any {
	var out []map[string]any
	for _, s := range req.System {
		out = append(out, map[string]any{"role": "system", "content": s})
	}
	for _, m := range req.Messages {
		switch m.Role {
		case agent.RoleTool:
			out = append(out, map[string]any{"role": "tool", "tool_call_id": m.ToolCallID, "content": m.Text})
		case agent.RoleAssistant:
			msg := map[string]any{"role": "assistant", "content": m.Text}
			if len(m.ToolCalls) > 0 {
				var calls []wireToolCall
				for _, c := range m.ToolCalls {
					w := wireToolCall{ID: c.ID, Type: "function"}
					w.Function.Name = c.Name
					w.Function.Arguments = string(c.Args)
					calls = append(calls, w)
				}
				msg["tool_calls"] = calls
			}
			out = append(out, msg)
		default:
			out = append(out, map[string]any{"role": "user", "content": m.Text})
		}
	}
	return out
}

func wireTools(specs []agent.ToolSpec) []map[string]any {
	var out []map[string]any
	for _, t := range specs {
		out = append(out, map[string]any{"type": "function", "function": map[string]any{
			"name": t.Name, "description": t.Description, "parameters": t.Parameters,
		}})
	}
	return out
}

func (o *OpenAICompatible) Step(ctx context.Context, req agent.StepRequest, onText func(string)) (agent.StepResult, error) {
	body := map[string]any{
		"model":          o.Model,
		"messages":       wireMessages(req),
		"stream":         true,
		"stream_options": map[string]bool{"include_usage": true},
	}
	if len(req.Tools) > 0 {
		body["tools"] = wireTools(req.Tools)
	}
	if o.Temperature != nil {
		body["temperature"] = *o.Temperature
	}
	b, _ := json.Marshal(body)
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, o.BaseURL+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return agent.StepResult{}, err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "text/event-stream")
	hr.Header.Set("Authorization", "Bearer "+o.APIKey)
	c := o.Client
	if c == nil {
		c = &http.Client{Timeout: 180 * time.Second}
	}
	res, err := c.Do(hr)
	if err != nil {
		return agent.StepResult{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return agent.StepResult{}, fmt.Errorf("provider status %d: %.200s", res.StatusCode, raw)
	}
	return readStream(res.Body, o.Model, onText)
}

func readStream(r io.Reader, fallbackModel string, onText func(string)) (agent.StepResult, error) {
	var text strings.Builder
	calls := map[int]*agent.ToolCall{}
	args := map[int]*strings.Builder{}
	out := agent.StepResult{Usage: agent.Usage{Model: fallbackModel}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content   string         `json:"content"`
					ToolCalls []wireToolCall `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return agent.StepResult{}, fmt.Errorf("provider stream: %w", err)
		}
		if chunk.Model != "" {
			out.Usage.Model = chunk.Model
		}
		if chunk.Usage != nil {
			out.Usage.TokensIn, out.Usage.TokensOut = chunk.Usage.PromptTokens, chunk.Usage.CompletionTokens
		}
		for _, ch := range chunk.Choices {
			if d := ch.Delta.Content; d != "" {
				text.WriteString(d)
				if onText != nil {
					onText(d)
				}
			}
			for _, tc := range ch.Delta.ToolCalls {
				c, ok := calls[tc.Index]
				if !ok {
					c = &agent.ToolCall{}
					calls[tc.Index] = c
					args[tc.Index] = &strings.Builder{}
				}
				if tc.ID != "" {
					c.ID = tc.ID
				}
				if tc.Function.Name != "" {
					c.Name = tc.Function.Name
				}
				args[tc.Index].WriteString(tc.Function.Arguments)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return agent.StepResult{}, fmt.Errorf("provider stream: %w", err)
	}
	out.Text = text.String()
	idx := make([]int, 0, len(calls))
	for i := range calls {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	for _, i := range idx {
		c := calls[i]
		a := args[i].String()
		if a == "" {
			a = "{}"
		}
		c.Args = json.RawMessage(a)
		if !json.Valid(c.Args) {
			c.Args, _ = json.Marshal(a)
		}
		out.ToolCalls = append(out.ToolCalls, *c)
	}
	return out, nil
}
