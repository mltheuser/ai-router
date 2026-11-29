package gitlab

import (
	"context"

	"github.com/mltheuser/ai-router/httpx"
	"github.com/mltheuser/ai-router/router/chat"
)

// The shared API is chat-completions style (a list of role-tagged messages),
// but this provider talks to OpenAI's Responses API: it is the only endpoint
// that combines reasoning with function tools, returns
// reasoning summaries, and delivers images inside tool results to the model.
// Responses takes a flat list of input items instead of messages; tool calls
// and tool results are items of their own rather than message fields.

func chatOpenAI(ctx context.Context, client *httpx.Client, req *chat.Request) (*chat.Response, error) {
	oReq := toResponsesRequest(req)

	// Streamed to outlast Cloudflare's timeout; see stream.go.
	oResp, err := postResponses(ctx, client, oReq)
	if err != nil {
		return nil, err
	}

	return mapResponsesResponse(oResp), nil
}
