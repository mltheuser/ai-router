package anthropic

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/mltheuser/ai-router/httpx"
	"github.com/mltheuser/ai-router/router/chat"
)

// stateFormat marks the provider state of a message this API generated: its
// Messages content blocks.
const stateFormat = "anthropic"

func (p *Provider) Chat(ctx context.Context, req *chat.Request) (*chat.Response, error) {
	maxTokens, err := p.maxTokens(ctx, req)
	if err != nil {
		return nil, err
	}

	aReq := toAnthropicRequest(req, maxTokens)

	var aResp anthropicChatResponse
	if err := p.client.Post(ctx, "/messages", aReq, &aResp); err != nil {
		return nil, err
	}

	return mapAnthropicResponse(&aResp)
}

// maxTokens is the max_tokens Anthropic requires on every request: the
// request's own, or else the model's output limit.
func (p *Provider) maxTokens(ctx context.Context, req *chat.Request) (int, error) {
	if req.MaxTokens != nil {
		return *req.MaxTokens, nil
	}
	var m anthropicModel
	if err := p.client.Get(ctx, "/models/"+url.PathEscape(req.Model), &m); err != nil {
		return 0, fmt.Errorf("looking up the output limit of model '%s': %w", req.Model, err)
	}
	if m.MaxTokens <= 0 {
		return 0, httpx.NewError(http.StatusBadGateway, fmt.Sprintf(
			"the Models API reports no output limit for model '%s'", req.Model))
	}
	return m.MaxTokens, nil
}
