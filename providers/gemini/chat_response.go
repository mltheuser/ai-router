package gemini

import (
	"net/http"

	"github.com/mltheuser/ai-router/httpx"
	"github.com/mltheuser/ai-router/router/chat"
)

type interaction struct {
	Model  string            `json:"model"`
	Status string            `json:"status"`
	Steps  []interactionStep `json:"steps"`
	Usage  interactionUsage  `json:"usage"`
}

// interactionStep flattens the consumed step variants: thought (Signature,
// Summary), model_output (Content) and function_call (ID, Name, Arguments).
type interactionStep struct {
	Type      string                 `json:"type"`
	Signature string                 `json:"signature"`
	Summary   []contentBlock         `json:"summary"`
	Content   []contentBlock         `json:"content"`
	ID        string                 `json:"id"`
	Name      string                 `json:"name"`
	Arguments map[string]interface{} `json:"arguments"`
}

// total_input_tokens includes cached tokens; total_output_tokens excludes
// thought tokens.
type interactionUsage struct {
	TotalInputTokens   int `json:"total_input_tokens"`
	TotalCachedTokens  int `json:"total_cached_tokens"`
	TotalOutputTokens  int `json:"total_output_tokens"`
	TotalThoughtTokens int `json:"total_thought_tokens"`
	TotalTokens        int `json:"total_tokens"`
}

func mapInteraction(gResp *interaction) (*chat.Response, error) {
	resp := chat.Response{
		Model: gResp.Model,
		Usage: chat.Usage{
			PromptTokens:     gResp.Usage.TotalInputTokens,
			CompletionTokens: gResp.Usage.TotalOutputTokens + gResp.Usage.TotalThoughtTokens,
			TotalTokens:      gResp.Usage.TotalTokens,
			ReasoningTokens:  gResp.Usage.TotalThoughtTokens,
			CacheReadTokens:  gResp.Usage.TotalCachedTokens,
		},
		Message: chat.Message{Role: chat.RoleAssistant},
	}

	var text string
	thoughts := 0
	for _, step := range gResp.Steps {
		switch step.Type {
		case "thought":
			if thoughts++; thoughts > 1 {
				return nil, httpx.NewError(http.StatusBadGateway,
					"the Gemini response has several thought steps; a chat message carries one reasoning signature")
			}
			resp.Message.ReasoningSignature = step.Signature
			resp.Message.ReasoningContent = blocksText(step.Summary)
		case "model_output":
			text += blocksText(step.Content)
		case "function_call":
			resp.Message.ToolCalls = append(resp.Message.ToolCalls, chat.ToolCall{
				ID:       step.ID,
				Function: chat.ToolCallFunction{Name: step.Name, Arguments: step.Arguments},
			})
		}
	}

	resp.Message.Content = chat.TextContent(text)
	resp.FinishReason = mapFinishReason(gResp.Status, len(resp.Message.ToolCalls) > 0)

	return &resp, nil
}

func blocksText(blocks []contentBlock) string {
	var text string
	for _, b := range blocks {
		text += b.Text
	}
	return text
}

// mapFinishReason derives the finish reason from Gemini's status. A status
// with no shared counterpart is forwarded as is.
func mapFinishReason(status string, hasToolCalls bool) chat.FinishReason {
	switch {
	case status == "incomplete":
		return chat.FinishReasonLength
	case hasToolCalls && (status == "completed" || status == "requires_action"):
		return chat.FinishReasonToolCalls
	case status == "completed":
		return chat.FinishReasonStop
	default:
		return chat.FinishReason(status)
	}
}
