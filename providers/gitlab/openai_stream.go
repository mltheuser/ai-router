package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/mltheuser/ai-router/httpx"
)

// responsesStreamingRequest is the request with stream set. Embedding keeps
// the copied request type unchanged: its fields are marshaled into the same
// object.
type responsesStreamingRequest struct {
	*responsesRequest
	Stream bool `json:"stream"`
}

// responsesStreamEvent is one server-sent event of a streamed Responses
// response. Only the type and the final response are read: the terminal
// event carries the whole response, in the shape of a non-streamed one.
type responsesStreamEvent struct {
	Type     string             `json:"type"`
	Response *responsesResponse `json:"response"`
}

// postResponses sends oReq to /responses as a stream and returns the response
// its terminal event carries.
func postResponses(ctx context.Context, client *httpx.Client, oReq *responsesRequest) (*responsesResponse, error) {
	body, err := client.PostBytes(ctx, "/openai/v1/responses", responsesStreamingRequest{responsesRequest: oReq, Stream: true})
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, cutOff()
	}
	if err != nil {
		return nil, err
	}

	for data := range events(body) {
		var ev responsesStreamEvent
		if err := json.Unmarshal(data, &ev); err != nil {
			return nil, fmt.Errorf("parsing stream event: %w", err)
		}
		switch ev.Type {
		case "response.completed", "response.incomplete":
			if ev.Response == nil {
				return nil, fmt.Errorf("parsing stream: %s without a response", ev.Type)
			}
			return ev.Response, nil
		case "response.failed", "error":
			return nil, httpx.NewError(http.StatusBadGateway, fmt.Sprintf("API error (in stream): %s", data))
		}
	}
	return nil, cutOff()
}
