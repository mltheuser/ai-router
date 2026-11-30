package gitlab

import (
	"net/http"

	"github.com/mltheuser/ai-router/httpx"
	"github.com/mltheuser/ai-router/router/chat"
)

type generateContentResponse struct {
	Candidates     []candidate `json:"candidates"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	UsageMetadata usageMetadata `json:"usageMetadata"`
	ModelVersion  string        `json:"modelVersion"`
}

type candidate struct {
	Content      content `json:"content"`
	FinishReason string  `json:"finishReason"`
}

// promptTokenCount includes cached tokens; candidatesTokenCount excludes
// thought tokens.
type usageMetadata struct {
	PromptTokenCount        int `json:"promptTokenCount"`
	CachedContentTokenCount int `json:"cachedContentTokenCount"`
	CandidatesTokenCount    int `json:"candidatesTokenCount"`
	ThoughtsTokenCount      int `json:"thoughtsTokenCount"`
	TotalTokenCount         int `json:"totalTokenCount"`
}

func mapGenerateContentResponse(gResp *generateContentResponse) (*chat.Response, error) {
	usage := gResp.UsageMetadata
	resp := chat.Response{
		Model: gResp.ModelVersion,
		Usage: chat.Usage{
			PromptTokens:     usage.PromptTokenCount,
			CompletionTokens: usage.CandidatesTokenCount + usage.ThoughtsTokenCount,
			TotalTokens:      usage.TotalTokenCount,
			ReasoningTokens:  usage.ThoughtsTokenCount,
			CacheReadTokens:  usage.CachedContentTokenCount,
		},
		Message: chat.Message{Role: chat.RoleAssistant, Content: chat.TextContent("")},
	}

	// Gemini answers a blocked prompt with a reason instead of a candidate.
	if len(gResp.Candidates) == 0 {
		if gResp.PromptFeedback.BlockReason == "" {
			return nil, untranslatable("it has no candidate")
		}
		resp.FinishReason = chat.FinishReason(gResp.PromptFeedback.BlockReason)
		return &resp, nil
	}

	parts := gResp.Candidates[0].Content.Parts
	signed := signedPart(parts)
	for i, p := range parts {
		if p.ThoughtSignature != "" {
			if i != signed {
				return nil, untranslatable("its thought signature is not on the first function call or the last text")
			}
			resp.Message.ReasoningSignature = p.ThoughtSignature
		}
		switch {
		case p.FunctionCall != nil:
			if p.FunctionCall.ID == "" {
				return nil, untranslatable("a function call has no id")
			}
			resp.Message.ToolCalls = append(resp.Message.ToolCalls, chat.ToolCall{
				ID: p.FunctionCall.ID,
				Function: chat.ToolCallFunction{
					Name:      p.FunctionCall.Name,
					Arguments: arguments(p.FunctionCall.Args),
				},
			})
		case p.Thought:
			resp.Message.ReasoningContent += p.Text
		case p.Text != "":
			resp.Message.Content = append(resp.Message.Content, chat.ContentPart{Type: chat.ContentPartText, Text: p.Text})
		}
	}

	resp.FinishReason = mapGeminiFinishReason(gResp.Candidates[0].FinishReason, len(resp.Message.ToolCalls) > 0)

	return &resp, nil
}

func untranslatable(why string) *httpx.Error {
	return httpx.NewError(http.StatusBadGateway, "the Gemini response cannot become a chat message: "+why)
}

// mapGeminiFinishReason forwards a reason with no shared counterpart as is. Gemini
// reports STOP for tool calls too.
func mapGeminiFinishReason(reason string, hasToolCalls bool) chat.FinishReason {
	switch {
	case reason == "MAX_TOKENS":
		return chat.FinishReasonLength
	case reason == "STOP" && hasToolCalls:
		return chat.FinishReasonToolCalls
	case reason == "STOP":
		return chat.FinishReasonStop
	default:
		return chat.FinishReason(reason)
	}
}
