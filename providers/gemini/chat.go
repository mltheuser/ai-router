package gemini

import (
	"context"
	"net/url"

	"github.com/mltheuser/ai-router/router/chat"
)

func (p *Provider) Chat(ctx context.Context, req *chat.Request) (*chat.Response, error) {
	gReq := toGenerateContentRequest(req)

	var gResp generateContentResponse
	path := "/models/" + url.PathEscape(req.Model) + ":generateContent"
	if err := p.client.Post(ctx, path, gReq, &gResp); err != nil {
		return nil, err
	}

	return mapGenerateContentResponse(&gResp)
}
