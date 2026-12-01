package gitlab

import (
	"context"
	"fmt"
	"net/http"

	"github.com/mltheuser/ai-router/httpx"
	"github.com/mltheuser/ai-router/router"
	"github.com/mltheuser/ai-router/router/chat"
)

type api int

const (
	anthropicAPI api = iota + 1
	openAIAPI
	vertexAPI
)

type model struct {
	id            string
	api           api
	contextWindow int
	// outputLimit is set for Anthropic models only: their API requires
	// max_tokens on every request.
	outputLimit int
}

// models is listed by hand, because the gateway has no models endpoint. Each
// must be on the gateway's allow-list: the proxy_provider entries in
// ai_gateway/model_selection/models.yml of GitLab's ai-assist repository. The
// limits are the vendors' own: Anthropic's Models API, OpenAI's context
// window less its 128,000 output tokens, and Gemini's inputTokenLimit.
var models = []model{
	{id: "claude-opus-5-5", api: anthropicAPI, contextWindow: 1_000_000, outputLimit: 128_000},
	{id: "claude-fable-5-2", api: anthropicAPI, contextWindow: 1_000_000, outputLimit: 128_000},
	{id: "claude-sonnet-5-5", api: anthropicAPI, contextWindow: 1_000_000, outputLimit: 128_000},
	{id: "gpt-6.2-astra", api: openAIAPI, contextWindow: 922_000},
	{id: "gpt-6.2-sol", api: openAIAPI, contextWindow: 922_000},
	{id: "gpt-6-luna", api: openAIAPI, contextWindow: 922_000},
	{id: "gemini-4-carbon", api: vertexAPI, contextWindow: 1_048_576},
	{id: "gemini-4-argon", api: vertexAPI, contextWindow: 1_048_576},
	{id: "gemini-4-neon", api: vertexAPI, contextWindow: 1_048_576},
	{id: "gemini-4-hydrogen", api: vertexAPI, contextWindow: 1_048_576},
}

var featuresOfEveryModel = []chat.Feature{
	chat.FeatureTools,
	chat.FeatureVision,
	chat.FeatureReasoning,
	chat.FeatureStructuredOutput,
}

// ListChatModels leaves the prices unset: GitLab bills in credits, not per
// token.
func (p *Provider) ListChatModels(_ context.Context) ([]chat.Model, error) {
	listed := make([]chat.Model, 0, len(models))
	for _, m := range models {
		listed = append(listed, chat.Model{
			ModelRef:      router.NewModelRef(p, m.id),
			Features:      featuresOfEveryModel,
			ContextWindow: m.contextWindow,
		})
	}
	return listed, nil
}

func lookupModel(id string) (model, error) {
	for _, m := range models {
		if m.id == id {
			return m, nil
		}
	}
	return model{}, httpx.NewError(http.StatusNotFound, fmt.Sprintf("model '%s' is not served by gitlab", id))
}
