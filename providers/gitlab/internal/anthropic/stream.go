package anthropic

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/mltheuser/ai-router/httpx"
	"github.com/mltheuser/ai-router/providers/gitlab/internal/sse"
	"github.com/mltheuser/ai-router/router/chat"
)

type streamingRequest struct {
	*anthropicChatRequest
	Stream bool `json:"stream"`
}

type streamEvent struct {
	Type         string                  `json:"type"`
	Message      *anthropicChatResponse  `json:"message"`
	Index        int                     `json:"index"`
	ContentBlock *anthropicResponseBlock `json:"content_block"`
	Delta        streamDelta             `json:"delta"`
	Usage        json.RawMessage         `json:"usage"`
	Error        json.RawMessage         `json:"error"`
}

type streamDelta struct {
	Type        string `json:"type"`
	Text        string `json:"text"`
	Thinking    string `json:"thinking"`
	PartialJSON string `json:"partial_json"`
	StopReason  string `json:"stop_reason"`
}

// Request is the body of a streamed Messages call. Anthropic requires
// max_tokens: the request's own, or else the model's output limit.
func Request(req *chat.Request, outputLimit int) any {
	maxTokens := outputLimit
	if req.MaxTokens != nil {
		maxTokens = *req.MaxTokens
	}
	return streamingRequest{anthropicChatRequest: toAnthropicRequest(req, maxTokens), Stream: true}
}

func Response(stream []byte) (*chat.Response, error) {
	msg, err := assemble(stream)
	if err != nil {
		return nil, err
	}
	return mapAnthropicResponse(msg), nil
}

func assemble(stream []byte) (*anthropicChatResponse, error) {
	var (
		msg      *anthropicChatResponse
		inputs   = map[int]*strings.Builder{}
		complete bool
	)

	for data := range sse.Events(stream) {
		var ev streamEvent
		if err := json.Unmarshal(data, &ev); err != nil {
			return nil, fmt.Errorf("parsing stream event: %w", err)
		}

		switch ev.Type {
		case "message_start":
			if ev.Message == nil {
				return nil, fmt.Errorf("parsing stream: message_start without a message")
			}
			msg = ev.Message
			msg.Content = nil
		case "error":
			return nil, httpx.NewError(http.StatusBadGateway, fmt.Sprintf("API error (in stream): %s", ev.Error))
		case "message_stop":
			complete = true
		}
		if msg == nil {
			continue
		}

		switch ev.Type {
		case "content_block_start":
			if ev.ContentBlock == nil || ev.Index != len(msg.Content) {
				return nil, fmt.Errorf("parsing stream: content block %d starts out of order", ev.Index)
			}
			msg.Content = append(msg.Content, *ev.ContentBlock)
		case "content_block_delta":
			if ev.Index < 0 || ev.Index >= len(msg.Content) {
				return nil, fmt.Errorf("parsing stream: delta for unknown content block %d", ev.Index)
			}
			block := &msg.Content[ev.Index]
			switch ev.Delta.Type {
			case "text_delta":
				block.Text += ev.Delta.Text
			case "thinking_delta":
				block.Thinking += ev.Delta.Thinking
			case "input_json_delta":
				if inputs[ev.Index] == nil {
					inputs[ev.Index] = &strings.Builder{}
				}
				inputs[ev.Index].WriteString(ev.Delta.PartialJSON)
			}
		case "message_delta":
			msg.StopReason = ev.Delta.StopReason
			// The usage here is cumulative. Unmarshaling onto the usage from
			// message_start overwrites only the fields the event carries.
			if len(ev.Usage) > 0 {
				if err := json.Unmarshal(ev.Usage, &msg.Usage); err != nil {
					return nil, fmt.Errorf("parsing stream usage: %w", err)
				}
			}
		}
	}

	if msg == nil || !complete {
		return nil, sse.Incomplete()
	}
	// A tool call's input arrives as JSON fragments; the start event carries
	// only an empty object.
	for i, input := range inputs {
		msg.Content[i].Input = json.RawMessage(input.String())
	}
	return msg, nil
}
