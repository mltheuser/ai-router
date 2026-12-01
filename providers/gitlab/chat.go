package gitlab

import (
	"context"
	"fmt"
	"net/url"

	"github.com/mltheuser/ai-router/providers/gitlab/internal/anthropic"
	"github.com/mltheuser/ai-router/providers/gitlab/internal/gemini"
	"github.com/mltheuser/ai-router/providers/gitlab/internal/openai"
	"github.com/mltheuser/ai-router/router/chat"
)

// Chat always streams from the gateway: Cloudflare, in front of it, answers
// 524 once a response has sent nothing for about 125 seconds.
func (p *Provider) Chat(ctx context.Context, req *chat.Request) (*chat.Response, error) {
	m, err := lookupModel(req.Model)
	if err != nil {
		return nil, err
	}
	gateway, err := p.gateway(ctx)
	if err != nil {
		return nil, err
	}

	var (
		path     string
		body     any
		response func(stream []byte) (*chat.Response, error)
	)
	switch m.api {
	case anthropicAPI:
		path, body, response = "/anthropic/v1/messages", anthropic.Request(req, m.outputLimit), anthropic.Response
	case openAIAPI:
		path, body, response = "/openai/v1/responses", openai.Request(req), openai.Response
	case vertexAPI:
		path, body, response = vertexPath(m.id), gemini.Request(req), gemini.Response
	default:
		return nil, fmt.Errorf("model '%s' names no API", m.id)
	}

	stream, err := gateway.PostBytes(ctx, path, body)
	if err != nil {
		return nil, err
	}
	return response(stream)
}

// The gateway replaces the project and location Vertex AI's paths name.
func vertexPath(model string) string {
	return "/vertex-ai/v1/projects/ai-router/locations/global/publishers/google/models/" +
		url.PathEscape(model) + ":streamGenerateContent?alt=sse"
}
