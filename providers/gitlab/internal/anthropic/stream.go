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

// stateFormat marks the provider state of a message the gateway generated,
// apart from the direct API's: reasoning state is bound to the account that
// produced it, and the gateway speaks from GitLab's.
const stateFormat = "gitlab/anthropic"

type streamingRequest struct {
	*anthropicChatRequest
	Stream bool `json:"stream"`
}

type streamEvent struct {
	Type         string                     `json:"type"`
	Message      *anthropicChatResponse     `json:"message"`
	Index        int                        `json:"index"`
	ContentBlock map[string]json.RawMessage `json:"content_block"`
	Delta        streamDelta                `json:"delta"`
	Usage        json.RawMessage            `json:"usage"`
	Error        json.RawMessage            `json:"error"`
}

type streamDelta struct {
	Type        string `json:"type"`
	Text        string `json:"text"`
	Thinking    string `json:"thinking"`
	Signature   string `json:"signature"`
	PartialJSON string `json:"partial_json"`
	StopReason  string `json:"stop_reason"`
}

// streamBlock is a content block under assembly: the block as it started,
// and what its deltas add to each of its fields.
type streamBlock struct {
	fields map[string]json.RawMessage
	deltas map[string]*strings.Builder
}

func (b *streamBlock) add(field, piece string) {
	if b.deltas[field] == nil {
		b.deltas[field] = &strings.Builder{}
	}
	b.deltas[field].WriteString(piece)
}

// block is the content block as a non-streamed response has it.
func (b *streamBlock) block() (json.RawMessage, error) {
	for field, delta := range b.deltas {
		// A tool call's input arrives as JSON fragments, and the block starts
		// with an empty object. A call cut off by the output limit keeps that.
		if field == "input" {
			if json.Valid([]byte(delta.String())) {
				b.fields[field] = json.RawMessage(delta.String())
			}
			continue
		}
		var start string
		_ = json.Unmarshal(b.fields[field], &start)
		text, err := json.Marshal(start + delta.String())
		if err != nil {
			return nil, err
		}
		b.fields[field] = text
	}
	return json.Marshal(b.fields)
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
	return mapAnthropicResponse(msg)
}

func assemble(stream []byte) (*anthropicChatResponse, error) {
	var (
		msg      *anthropicChatResponse
		blocks   []*streamBlock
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
			if ev.ContentBlock == nil || ev.Index != len(blocks) {
				return nil, fmt.Errorf("parsing stream: content block %d starts out of order", ev.Index)
			}
			blocks = append(blocks, &streamBlock{fields: ev.ContentBlock, deltas: map[string]*strings.Builder{}})
		case "content_block_delta":
			if ev.Index < 0 || ev.Index >= len(blocks) {
				return nil, fmt.Errorf("parsing stream: delta for unknown content block %d", ev.Index)
			}
			block := blocks[ev.Index]
			switch ev.Delta.Type {
			case "text_delta":
				block.add("text", ev.Delta.Text)
			case "thinking_delta":
				block.add("thinking", ev.Delta.Thinking)
			case "signature_delta":
				block.add("signature", ev.Delta.Signature)
			case "input_json_delta":
				block.add("input", ev.Delta.PartialJSON)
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
	for i, b := range blocks {
		block, err := b.block()
		if err != nil {
			return nil, fmt.Errorf("parsing stream: content block %d: %w", i, err)
		}
		msg.Content = append(msg.Content, block)
	}
	return msg, nil
}
