package anthropic

import (
	"encoding/json"
	"fmt"

	"github.com/mltheuser/ai-router/router/chat"
)

// --- Anthropic wire types (response) ---

// Content keeps every block as received: the blocks go back to Anthropic
// unchanged, thinking blocks with their signatures and in their place.
type anthropicChatResponse struct {
	ID         string            `json:"id"`
	Type       string            `json:"type"`
	Role       string            `json:"role"`
	Model      string            `json:"model"`
	StopReason string            `json:"stop_reason"`
	Content    []json.RawMessage `json:"content"`
	Usage      anthropicUsage    `json:"usage"`
}

// anthropicResponseBlock flattens what the shared message reads of a block.
// Input is left raw so tool arguments are decoded once, into a map.
type anthropicResponseBlock struct {
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	Thinking string          `json:"thinking"`
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Input    json.RawMessage `json:"input"`
}

type anthropicUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	OutputTokensDetails      struct {
		ThinkingTokens int `json:"thinking_tokens"`
	} `json:"output_tokens_details"`
}

// --- Response translation ---

func mapAnthropicResponse(aResp *anthropicChatResponse) (*chat.Response, error) {
	// input_tokens excludes cached tokens, both reads and writes.
	promptTokens := aResp.Usage.InputTokens + aResp.Usage.CacheReadInputTokens + aResp.Usage.CacheCreationInputTokens
	resp := chat.Response{
		Model: aResp.Model,
		Usage: chat.Usage{
			PromptTokens:     promptTokens,
			CompletionTokens: aResp.Usage.OutputTokens,
			TotalTokens:      promptTokens + aResp.Usage.OutputTokens,
			ReasoningTokens:  aResp.Usage.OutputTokensDetails.ThinkingTokens,
			CacheReadTokens:  aResp.Usage.CacheReadInputTokens,
		},
		Message: chat.Message{Role: chat.RoleAssistant},
	}

	var text, reasoning string
	var toolCalls []chat.ToolCall
	var turn []json.RawMessage
	for _, raw := range aResp.Content {
		var b anthropicResponseBlock
		if err := json.Unmarshal(raw, &b); err != nil {
			return nil, fmt.Errorf("parsing content block: %w", err)
		}
		// Anthropic rejects an empty text block in a request, so it is not
		// kept for replay.
		if b.Type == "text" && b.Text == "" {
			continue
		}
		turn = append(turn, raw)
		switch b.Type {
		case "text":
			text += b.Text
		case "thinking":
			reasoning += b.Thinking
		case "tool_use":
			toolCalls = append(toolCalls, chat.ToolCall{
				ID: b.ID,
				Function: chat.ToolCallFunction{
					Name:      b.Name,
					Arguments: parseToolInput(b.Input),
				},
			})
		}
	}

	state, err := chat.NewProviderState(stateFormat, turn)
	if err != nil {
		return nil, err
	}
	resp.Message.Content = chat.TextContent(text)
	resp.Message.ReasoningContent = reasoning
	resp.Message.ToolCalls = toolCalls
	resp.Message.ProviderState = state

	resp.FinishReason = mapStopReason(aResp.StopReason)

	return &resp, nil
}

// parseToolInput decodes a tool_use input object into a map.
func parseToolInput(raw json.RawMessage) map[string]interface{} {
	args := map[string]interface{}{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &args)
	}
	return args
}

// mapStopReason maps Anthropic stop reasons to the shared FinishReason.
func mapStopReason(reason string) chat.FinishReason {
	switch reason {
	case "end_turn", "stop_sequence", "":
		return chat.FinishReasonStop
	case "tool_use":
		return chat.FinishReasonToolCalls
	case "max_tokens", "model_context_window_exceeded":
		return chat.FinishReasonLength
	case "refusal":
		return chat.FinishReasonContentFilter
	default:
		return chat.FinishReason(reason)
	}
}
