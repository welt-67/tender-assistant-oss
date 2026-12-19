package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenAICompatible(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("bad request %s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["response_format"] == nil {
			t.Error("JSON mode not requested")
		}
		if _, ok := body["temperature"]; ok {
			t.Error("temperature sent although unset (OpenAI reasoning models reject it)")
		}
		_, _ = w.Write([]byte(`{"model":"m-1","choices":[{"message":{"content":"{\"facts\":[]}"}}],"usage":{"prompt_tokens":10,"completion_tokens":3}}`))
	}))
	defer srv.Close()
	p := &OpenAICompatible{BaseURL: srv.URL, APIKey: "k", Model: "m"}
	res, err := p.Complete(context.Background(), Request{Task: "extract_facts", System: "s", Input: "i", JSON: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != `{"facts":[]}` || res.Model != "m-1" || res.TokensIn != 10 || res.TokensOut != 3 {
		t.Fatalf("%+v", res)
	}
}

func TestCostUnknownModelUsesMostExpensive(t *testing.T) {
	g := NewGateway(Mock{}, map[string]Price{"cheap": {InCents: 10, OutCents: 10}, "dear": {InCents: 100, OutCents: 300}})
	if got := g.Cost("unknown", 1_000_000, 1_000_000); got != 400 {
		t.Fatalf("cost %v", got)
	}
	if got := g.Cost("cheap", 1_000_000, 0); got != 10 {
		t.Fatalf("cost %v", got)
	}
}
