package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/welt-67/tender-assistant/pkg/agent"
)

var scopeTender = regexp.MustCompile(`tender_id: ([0-9a-f-]{36})`)

func (Mock) Step(_ context.Context, req agent.StepRequest, onText func(string)) (agent.StepResult, error) {
	usage := agent.Usage{Model: MockModel, TokensIn: EstimateTokens(strings.Join(req.System, "") + historyText(req.Messages))}
	if n := len(req.Messages); n > 0 && req.Messages[n-1].Role == agent.RoleTool {
		text := mockDigest(req.Messages)
		usage.TokensOut = EstimateTokens(text)
		if onText != nil {
			onText(text)
		}
		return agent.StepResult{Text: text, Usage: usage}, nil
	}
	call, ok := mockChoose(req)
	if !ok {
		text := "Dazu habe ich kein passendes Werkzeug."
		if onText != nil {
			onText(text)
		}
		return agent.StepResult{Text: text, Usage: usage}, nil
	}
	usage.TokensOut = EstimateTokens(string(call.Args))
	return agent.StepResult{ToolCalls: []agent.ToolCall{call}, Usage: usage}, nil
}

func historyText(ms []agent.Message) string {
	var b strings.Builder
	for _, m := range ms {
		b.WriteString(m.Text)
	}
	return b.String()
}

func mockChoose(req agent.StepRequest) (agent.ToolCall, bool) {
	offered := map[string]bool{}
	for _, t := range req.Tools {
		offered[t.Name] = true
	}
	var q string
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == agent.RoleUser {
			q = req.Messages[i].Text
			break
		}
	}
	low := strings.ToLower(q)
	tender := ""
	if m := scopeTender.FindStringSubmatch(strings.Join(req.System, "\n")); m != nil {
		tender = m[1]
	}
	with := func(args map[string]any) map[string]any {
		if tender != "" {
			args["tender_id"] = tender
		}
		return args
	}
	type rule struct {
		tool  string
		match []string
		args  func() map[string]any
		scope bool
	}
	rules := []rule{
		{"set_tender_status", []string{"als abgegeben", "markiere"}, func() map[string]any { return with(map[string]any{"status": "submitted"}) }, true},
		{"get_checklist", []string{"checkliste", "fehlt", "nachweis", "referenz"}, func() map[string]any { return with(map[string]any{}) }, true},
		{"search_documents", []string{"wo steht", "suche", "steht"}, func() map[string]any { return with(map[string]any{"query": q}) }, false},
		{"list_tenders", []string{"gewonnen"}, func() map[string]any { return map[string]any{"status": "won"} }, false},
		{"list_tenders", []string{"frist", "abgabe", "woche"}, func() map[string]any { return map[string]any{"due_within_days": 7} }, false},
		{"get_tender", []string{""}, func() map[string]any { return with(map[string]any{}) }, true},
		{"list_tenders", []string{""}, func() map[string]any { return map[string]any{} }, false},
	}
	for _, r := range rules {
		if !offered[r.tool] || (r.scope && tender == "") {
			continue
		}
		for _, m := range r.match {
			if strings.Contains(low, m) {
				args, _ := json.Marshal(r.args())
				return agent.ToolCall{ID: fmt.Sprintf("mock-%d-%s", len(req.Messages), r.tool), Name: r.tool, Args: args}, true
			}
		}
	}
	return agent.ToolCall{}, false
}

func mockDigest(ms []agent.Message) string {
	var parts []string
	for i := len(ms) - 1; i >= 0 && ms[i].Role == agent.RoleTool; i-- {
		parts = append([]string{digestLine(ms[i].Text)}, parts...)
	}
	return "Das habe ich gefunden:\n" + strings.Join(parts, "\n")
}

func digestLine(raw string) string {
	var r struct {
		Error  string `json:"error"`
		Status string `json:"status"`
		Title  string `json:"title"`
		Hits   []struct {
			Filename string `json:"filename"`
			Page     int    `json:"page"`
			Snippet  string `json:"snippet"`
		} `json:"hits"`
		Tenders []struct {
			Title    string `json:"title"`
			Deadline string `json:"deadline"`
			Status   string `json:"status"`
		} `json:"tenders"`
	}
	if json.Unmarshal([]byte(raw), &r) != nil {
		return raw
	}
	var lines []string
	switch {
	case r.Error != "":
		lines = append(lines, "Fehler: "+r.Error)
	case r.Hits != nil:
		for _, h := range r.Hits {
			lines = append(lines, fmt.Sprintf("- %s (%s, S. %d)", strings.Join(strings.Fields(h.Snippet), " "), h.Filename, h.Page))
		}
	case r.Tenders != nil:
		for _, t := range r.Tenders {
			lines = append(lines, fmt.Sprintf("- %s (%s, Frist %s)", t.Title, t.Status, t.Deadline))
		}
	case r.Status != "" && r.Title != "":
		lines = append(lines, fmt.Sprintf("Status von %s ist jetzt %s.", r.Title, r.Status))
	}
	if len(lines) == 0 {
		if len(raw) > 400 {
			raw = raw[:400] + "…"
		}
		return raw
	}
	return strings.Join(lines, "\n")
}
