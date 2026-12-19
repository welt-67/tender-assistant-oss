package llm

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envFloat(key string, fallback float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(key), 64); err == nil {
		return v
	}
	return fallback
}

func FromEnv() (*Gateway, error) {
	g, err := completionFromEnv()
	if err != nil {
		return nil, err
	}
	return withDecider(g)
}

func withDecider(g *Gateway) (*Gateway, error) {
	def := "off"
	switch env("LLM_PROVIDER", "mock") {
	case "mock":
		def = "mock"
	case "openai":
		def = "openai"
	}
	switch p := env("DECIDER_PROVIDER", def); p {
	case "off":
		return g, nil
	case "mock":
		g.AddPrice(MockDecisionModel, Price{InCents: 10})
		return g.WithDecider(MockDecider{}), nil
	case "openai":
		key := env("LLM_API_KEY", os.Getenv("OPENAI_API_KEY"))
		if key == "" {
			return nil, errors.New("DECIDER_PROVIDER=openai needs OPENAI_API_KEY (or LLM_API_KEY); see .env.example")
		}
		model := env("DECIDER_MODEL", OpenAIDecisionModel)
		// Euro cents per million input tokens; output is not billed. Default: USD 0.10 list price (2026-12)
		// plus 10 % for EU regional processing, rounded up.
		g.AddPrice(model, Price{InCents: envFloat("DECIDER_PRICE_IN_CENTS", 11)})
		return g.WithDecider(&OpenAIDecisions{BaseURL: env("LLM_BASE_URL", OpenAIBaseURL), APIKey: key, Model: model}), nil
	default:
		return nil, fmt.Errorf("unknown DECIDER_PROVIDER %q", p)
	}
}

func completionFromEnv() (*Gateway, error) {
	switch p := env("LLM_PROVIDER", "mock"); p {
	case "mock":
		return NewGateway(Mock{}, map[string]Price{MockModel: {InCents: 20, OutCents: 60}}), nil
	case "openai":

		key := env("LLM_API_KEY", os.Getenv("OPENAI_API_KEY"))
		if key == "" {
			return nil, errors.New("LLM_PROVIDER=openai needs OPENAI_API_KEY (or LLM_API_KEY); see .env.example")
		}
		model := env("LLM_MODEL", "gpt-6.1-terra")
		prov := &OpenAICompatible{BaseURL: env("LLM_BASE_URL", OpenAIBaseURL), APIKey: key, Model: model}
		// Euro cents per million tokens. Defaults: gpt-6.1-terra list price USD 1 / 5 (2026-12), rounded up to EUR.
		price := Price{InCents: envFloat("LLM_PRICE_IN_CENTS", 100), OutCents: envFloat("LLM_PRICE_OUT_CENTS", 500)}
		return NewGateway(prov, map[string]Price{model: price}), nil
	case "openai-compatible":
		model := env("LLM_MODEL", "")
		key := os.Getenv("LLM_API_KEY")
		if model == "" || key == "" {
			return nil, errors.New("LLM_PROVIDER=openai-compatible needs LLM_MODEL and LLM_API_KEY")
		}
		zero := 0.0
		prov := &OpenAICompatible{BaseURL: env("LLM_BASE_URL", "https://api.mistral.ai/v1"), APIKey: key, Model: model,
			Temperature: &zero}

		price := Price{InCents: envFloat("LLM_PRICE_IN_CENTS", 300), OutCents: envFloat("LLM_PRICE_OUT_CENTS", 1000)}
		return NewGateway(prov, map[string]Price{model: price}), nil
	default:
		return nil, fmt.Errorf("unknown LLM_PROVIDER %q", p)
	}
}
