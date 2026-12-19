package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type OpenAICompatible struct {
	BaseURL string
	APIKey  string
	Model   string
	// Temperature is sent only when set: OpenAI reasoning models reject anything but the default.
	Temperature *float64
	Client      *http.Client
}

const OpenAIBaseURL = "https://api.openai.com/v1"

func (o *OpenAICompatible) Name() string { return "openai-compatible:" + o.Model }

func (o *OpenAICompatible) Complete(ctx context.Context, req Request) (Response, error) {
	body := map[string]any{
		"model": o.Model,
		"messages": []map[string]string{
			{"role": "system", "content": req.System},
			{"role": "user", "content": req.Input},
		},
	}
	if o.Temperature != nil {
		body["temperature"] = *o.Temperature
	}
	if req.JSON {
		body["response_format"] = map[string]string{"type": "json_object"}
	}
	b, _ := json.Marshal(body)
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, o.BaseURL+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return Response{}, err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Authorization", "Bearer "+o.APIKey)
	c := o.Client
	if c == nil {
		c = &http.Client{Timeout: 120 * time.Second}
	}
	res, err := c.Do(hr)
	if err != nil {
		return Response{}, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 10<<20))
	if res.StatusCode != http.StatusOK {
		return Response{}, fmt.Errorf("provider status %d: %.200s", res.StatusCode, raw)
	}
	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return Response{}, fmt.Errorf("provider response: %w", err)
	}
	if len(out.Choices) == 0 {
		return Response{}, fmt.Errorf("provider returned no choices")
	}
	model := out.Model
	if model == "" {
		model = o.Model
	}
	return Response{Output: out.Choices[0].Message.Content, Model: model,
		TokensIn: out.Usage.PromptTokens, TokensOut: out.Usage.CompletionTokens}, nil
}
