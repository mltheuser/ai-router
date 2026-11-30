package gemini

import (
	"context"
	_ "embed"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/mltheuser/ai-router/router"
	"github.com/mltheuser/ai-router/router/chat"
	"gopkg.in/yaml.v3"
)

type modelsResponse struct {
	Models        []geminiModel `json:"models"`
	NextPageToken string        `json:"nextPageToken"`
}

type geminiModel struct {
	// Name is the model ID prefixed with "models/".
	Name            string `json:"name"`
	InputTokenLimit int    `json:"inputTokenLimit"`
	Thinking        bool   `json:"thinking"`
}

type chatMeta struct {
	Features       []chat.Feature `yaml:"features"`
	CostPerMInput  *float64       `yaml:"cost_per_m_input"`
	CostPerMOutput *float64       `yaml:"cost_per_m_output"`
}

//go:embed models.yaml
var modelsYAML []byte

// knownModels is models.yaml, by use case and then by model ID.
var knownModels = func() (known struct {
	Chat map[string]chatMeta `yaml:"chat"`
},
) {
	if err := yaml.Unmarshal(modelsYAML, &known); err != nil {
		panic(fmt.Sprintf("parsing gemini models.yaml: %v", err))
	}
	return known
}()

// ListChatModels returns the models the key can use that models.yaml describes.
func (p *Provider) ListChatModels(ctx context.Context) ([]chat.Model, error) {
	var models []chat.Model

	pageToken := ""
	for {
		query := url.Values{}
		query.Set("pageSize", "1000")
		if pageToken != "" {
			query.Set("pageToken", pageToken)
		}

		var resp modelsResponse
		if err := p.client.Get(ctx, "/models?"+query.Encode(), &resp); err != nil {
			return nil, fmt.Errorf("listing gemini models: %w", err)
		}

		for _, m := range resp.Models {
			id := strings.TrimPrefix(m.Name, "models/")
			if meta, ok := knownModels.Chat[id]; ok {
				models = append(models, p.convertModel(id, m, meta))
			}
		}

		if resp.NextPageToken == "" {
			break
		}
		pageToken = resp.NextPageToken
	}

	return models, nil
}

func (p *Provider) convertModel(id string, m geminiModel, meta chatMeta) chat.Model {
	features := slices.Clone(meta.Features)
	if m.Thinking {
		features = append(features, chat.FeatureReasoning)
	}
	return chat.Model{
		ModelRef:       router.NewModelRef(p, id),
		Features:       features,
		ContextWindow:  m.InputTokenLimit,
		CostPerMInput:  meta.CostPerMInput,
		CostPerMOutput: meta.CostPerMOutput,
	}
}
