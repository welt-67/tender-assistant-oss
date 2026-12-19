package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// OpenAIDecisionModel is the only model the OpenAI Decisions API accepts (2026-12-17).
const OpenAIDecisionModel = "gpt-6-luna"

type OpenAIDecisions struct {
	BaseURL string
	APIKey  string
	Model   string
	Client  *http.Client
}

func (o *OpenAIDecisions) Name() string { return "openai-decisions:" + o.Model }

type oaQuestion struct {
	Type         QuestionType `json:"type"`
	Name         string       `json:"name"`
	Instructions string       `json:"instructions"`
	Choices      []oaChoice   `json:"choices,omitempty"`
	Levels       []oaLevel    `json:"levels,omitempty"`
}

type oaChoice struct {
	Value       string `json:"value"`
	Description string `json:"description,omitempty"`
}

type oaLevel struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

func (o *OpenAIDecisions) Decide(ctx context.Context, req DecideRequest) (DecideResponse, error) {
	qs := make([]oaQuestion, 0, len(req.Questions))
	for _, q := range req.Questions {
		oq := oaQuestion{Type: q.Type, Name: q.Name, Instructions: q.Instructions}
		for _, c := range q.Choices {
			oq.Choices = append(oq.Choices, oaChoice{c.Value, c.Description})
		}
		for _, l := range q.Levels {
			oq.Levels = append(oq.Levels, oaLevel{l.Label, l.Description})
		}
		qs = append(qs, oq)
	}
	body := map[string]any{"model": o.Model, "input": req.Input, "questions": qs}
	if req.CacheKey != "" {
		body["prompt_cache_key"] = req.CacheKey
	}
	b, _ := json.Marshal(body)
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, o.BaseURL+"/decisions", bytes.NewReader(b))
	if err != nil {
		return DecideResponse{}, err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Authorization", "Bearer "+o.APIKey)
	c := o.Client
	if c == nil {
		c = &http.Client{Timeout: 60 * time.Second}
	}
	res, err := c.Do(hr)
	if err != nil {
		return DecideResponse{}, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 10<<20))
	if res.StatusCode != http.StatusOK {
		return DecideResponse{}, fmt.Errorf("decisions status %d: %.200s", res.StatusCode, raw)
	}
	var out struct {
		Model   string `json:"model"`
		Answers []struct {
			Type          QuestionType    `json:"type"`
			Name          string          `json:"name"`
			Probability   float64         `json:"probability"`
			Choice        string          `json:"choice"`
			Score         float64         `json:"score"`
			Confidence    float64         `json:"confidence"`
			Probabilities json.RawMessage `json:"probabilities"`
		} `json:"answers"`
		Usage struct {
			InputTokens        int `json:"input_tokens"`
			InputTokensDetails struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"input_tokens_details"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return DecideResponse{}, fmt.Errorf("decisions response: %w", err)
	}
	resp := DecideResponse{Model: out.Model, TokensIn: out.Usage.InputTokens, CachedTokens: out.Usage.InputTokensDetails.CachedTokens}
	if resp.Model == "" {
		resp.Model = o.Model
	}
	if resp.TokensIn == 0 {
		resp.TokensIn = EstimateTokens(req.Input)
	}
	for _, a := range out.Answers {
		ans := Answer{Name: a.Name, Type: a.Type, Probability: a.Probability, Choice: a.Choice, Score: a.Score,
			Confidence: a.Confidence, Probabilities: probabilities(a.Probabilities)}
		if a.Type == "refusal" {
			ans.Refused = true
			for _, q := range req.Questions {
				if q.Name == a.Name {
					ans.Type = q.Type
				}
			}
		}
		resp.Answers = append(resp.Answers, ans)
	}
	return resp, nil
}

// probabilities accepts both shapes seen in the docs: an object {value: p} (choice) and an array of
// {value, label, probability} (score, value = level index).
func probabilities(raw json.RawMessage) map[string]float64 {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var obj map[string]float64
	if json.Unmarshal(raw, &obj) == nil {
		return obj
	}
	var arr []struct {
		Value       any     `json:"value"`
		Label       string  `json:"label"`
		Probability float64 `json:"probability"`
	}
	if json.Unmarshal(raw, &arr) != nil {
		return nil
	}
	m := make(map[string]float64, len(arr))
	for _, e := range arr {
		key := e.Label
		if key == "" {
			switch v := e.Value.(type) {
			case string:
				key = v
			case float64:
				key = strconv.Itoa(int(v))
			}
		}
		m[key] = e.Probability
	}
	return m
}
