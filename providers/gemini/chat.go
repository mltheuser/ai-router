package gemini

import (
	"context"

	"github.com/mltheuser/ai-router/router/chat"
)

func (p *Provider) Chat(ctx context.Context, req *chat.Request) (*chat.Response, error) {
	gReq := toInteractionRequest(req)

	var gResp interaction
	if err := p.client.Post(ctx, "/interactions", gReq, &gResp); err != nil {
		return nil, err
	}

	return mapInteraction(&gResp)
}
