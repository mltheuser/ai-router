package gitlab

import (
	"context"

	"github.com/mltheuser/ai-router/router/chat"
)

// Chat sends the request to the gateway's proxy for the model's vendor, in
// that vendor's own API.
func (p *Provider) Chat(ctx context.Context, req *chat.Request) (*chat.Response, error) {
	m, err := lookupModel(req.Model)
	if err != nil {
		return nil, err
	}
	client, err := p.client(ctx)
	if err != nil {
		return nil, err
	}

	switch m.family {
	case openAI:
		return chatOpenAI(ctx, client, req)
	case gemini:
		return chatGemini(ctx, client, req)
	default:
		return chatAnthropic(ctx, client, req)
	}
}
