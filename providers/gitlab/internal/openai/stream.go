package openai

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/mltheuser/ai-router/httpx"
	"github.com/mltheuser/ai-router/providers/gitlab/internal/sse"
	"github.com/mltheuser/ai-router/router/chat"
)

// stateFormat marks the provider state of a message the gateway generated,
// apart from the direct API's: reasoning state is bound to the account that
// produced it, and the gateway speaks from GitLab's.
const stateFormat = "gitlab/openai"

type streamingRequest struct {
	*responsesRequest
	Stream bool `json:"stream"`
}

// streamEvent reads only what the final event carries: the whole response,
// in the shape of a non-streamed one.
type streamEvent struct {
	Type     string             `json:"type"`
	Response *responsesResponse `json:"response"`
}

func Request(req *chat.Request) any {
	return streamingRequest{responsesRequest: toResponsesRequest(req), Stream: true}
}

func Response(stream []byte) (*chat.Response, error) {
	for data := range sse.Events(stream) {
		var ev streamEvent
		if err := json.Unmarshal(data, &ev); err != nil {
			return nil, fmt.Errorf("parsing stream event: %w", err)
		}
		switch ev.Type {
		case "response.completed", "response.incomplete":
			if ev.Response == nil {
				return nil, fmt.Errorf("parsing stream: %s without a response", ev.Type)
			}
			return mapResponsesResponse(ev.Response)
		case "response.failed", "error":
			return nil, httpx.NewError(http.StatusBadGateway, fmt.Sprintf("API error (in stream): %s", data))
		}
	}
	return nil, sse.Incomplete()
}
