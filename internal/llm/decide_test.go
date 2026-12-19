package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestOpenAIDecisions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/decisions" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("bad request %s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		var body struct {
			Model     string           `json:"model"`
			Input     string           `json:"input"`
			Questions []map[string]any `json:"questions"`
			CacheKey  string           `json:"prompt_cache_key"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Model != OpenAIDecisionModel || body.Input != "Seite 1" || len(body.Questions) != 4 || body.CacheKey != "sha" {
			t.Errorf("body %+v", body)
		}
		if _, ok := body.Questions[0]["choices"]; ok {
			t.Error("predicate sent with choices")
		}
		_, _ = w.Write([]byte(`{"model":"gpt-6-luna-2026-10","answers":[
			{"type":"predicate","name":"has_deadline","probability":0.93},
			{"type":"choice","name":"section","choice":"bewerbungsbedingungen","confidence":0.8,
			 "probabilities":{"bewerbungsbedingungen":0.8,"other":0.2}},
			{"type":"score","name":"relevance","score":1.6,"confidence":0.7,
			 "probabilities":[{"value":0,"label":"none","probability":0.1},{"value":1,"label":"some","probability":0.2},{"value":2,"label":"core","probability":0.7}]},
			{"type":"refusal","name":"legal"}],
			"usage":{"input_tokens":2048,"input_tokens_details":{"cached_tokens":1024}}}`))
	}))
	defer srv.Close()
	d := &OpenAIDecisions{BaseURL: srv.URL, APIKey: "k", Model: OpenAIDecisionModel}
	res, err := d.Decide(context.Background(), DecideRequest{Task: "gate_pages", Input: "Seite 1", CacheKey: "sha", Questions: []Question{
		{Type: Predicate, Name: "has_deadline", Instructions: "Nennt die Seite eine Frist?"},
		{Type: Choice, Name: "section", Instructions: "Abschnitt?", Choices: []Option{{Value: "bewerbungsbedingungen"}, {Value: DecisionOther}}},
		{Type: Score, Name: "relevance", Instructions: "Relevanz?", Levels: []Level{{"none", "a"}, {"some", "b"}, {"core", "c"}}},
		{Type: Predicate, Name: "legal", Instructions: "x"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Model != "gpt-6-luna-2026-10" || res.TokensIn != 2048 || res.CachedTokens != 1024 || len(res.Answers) != 4 {
		t.Fatalf("%+v", res)
	}
	if a, _ := res.Get("has_deadline"); a.Probability != 0.93 {
		t.Errorf("predicate %+v", a)
	}
	if a, _ := res.Get("section"); a.Choice != "bewerbungsbedingungen" || a.Probabilities["other"] != 0.2 {
		t.Errorf("choice %+v", a)
	}
	if a, _ := res.Get("relevance"); a.Score != 1.6 || a.Probabilities["core"] != 0.7 {
		t.Errorf("score %+v", a)
	}
	if a, _ := res.Get("legal"); !a.Refused || a.Type != Predicate {
		t.Errorf("refusal %+v", a)
	}
}

func TestDecideRequestValidate(t *testing.T) {
	ok := Question{Type: Predicate, Name: "a", Instructions: "x"}
	cases := map[string]DecideRequest{
		"no questions": {},
		"duplicate":    {Questions: []Question{ok, ok}},
		"one choice":   {Questions: []Question{{Type: Choice, Name: "c", Choices: []Option{{Value: "x"}}}}},
		"11 levels":    {Questions: []Question{{Type: Score, Name: "s", Levels: make([]Level, 11)}}},
		"bad type":     {Questions: []Question{{Type: "free_text", Name: "f"}}},
	}
	for name, r := range cases {
		if r.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := (DecideRequest{Questions: []Question{ok}}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestDecideWithoutDecider(t *testing.T) {
	g := NewGateway(Mock{}, nil)
	if g.CanDecide() {
		t.Fatal("decider configured")
	}
	_, err := g.Decide(context.Background(), nil, uuid.New(), nil, DecideRequest{})
	if !errors.Is(err, ErrNoDecider) {
		t.Fatalf("err %v", err)
	}
}

func TestMockDeciderIsRecallSafe(t *testing.T) {
	res, err := MockDecider{}.Decide(context.Background(), DecideRequest{
		Input: "Bewerbungsbedingungen: Angebotsfrist 12.02.2027",
		Questions: []Question{
			{Type: Predicate, Name: "p"},
			{Type: Choice, Name: "c", Choices: []Option{{Value: "lv", Description: "Leistungsverzeichnis"},
				{Value: "bb", Description: "Bewerbungsbedingungen"}, {Value: DecisionOther}}},
			{Type: Choice, Name: "none", Choices: []Option{{Value: "x"}, {Value: DecisionOther}}},
			{Type: Score, Name: "s", Levels: make([]Level, 3)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if a, _ := res.Get("p"); a.Probability != 0.5 {
		t.Errorf("predicate %v", a.Probability)
	}
	if a, _ := res.Get("c"); a.Choice != "bb" {
		t.Errorf("choice %q", a.Choice)
	}
	if a, _ := res.Get("none"); a.Choice != DecisionOther {
		t.Errorf("fallback %q", a.Choice)
	}
	if a, _ := res.Get("s"); a.Score != 1 {
		t.Errorf("score %v", a.Score)
	}
}
