package gitlab

import (
	"strings"

	"github.com/mltheuser/ai-router/router/chat"
)

// generateContentRequest has no store field, unlike the gemini provider's:
// Vertex AI, behind the gateway, rejects it as an unknown name.
type generateContentRequest struct {
	SystemInstruction *content         `json:"systemInstruction,omitempty"`
	Contents          []content        `json:"contents"`
	Tools             []tool           `json:"tools,omitempty"`
	GenerationConfig  generationConfig `json:"generationConfig"`
}

type tool struct {
	FunctionDeclarations []functionDeclaration `json:"functionDeclarations"`
}

type functionDeclaration struct {
	Name                 string                 `json:"name"`
	Description          string                 `json:"description,omitempty"`
	ParametersJSONSchema map[string]interface{} `json:"parametersJsonSchema,omitempty"`
}

type generationConfig struct {
	ThinkingConfig     thinkingConfig         `json:"thinkingConfig"`
	MaxOutputTokens    *int                   `json:"maxOutputTokens,omitempty"`
	ResponseMimeType   string                 `json:"responseMimeType,omitempty"`
	ResponseJSONSchema map[string]interface{} `json:"responseJsonSchema,omitempty"`
}

type thinkingConfig struct {
	ThinkingLevel   string `json:"thinkingLevel"`
	IncludeThoughts bool   `json:"includeThoughts"`
}

func toGenerateContentRequest(req *chat.Request) *generateContentRequest {
	gReq := &generateContentRequest{
		GenerationConfig: generationConfig{
			ThinkingConfig: thinkingConfig{
				ThinkingLevel:   thinkingLevel(req.ReasoningEffort),
				IncludeThoughts: true,
			},
			MaxOutputTokens: req.MaxTokens,
		},
	}

	var system []string
	// A functionResponse must name its tool, which a shared tool message does not.
	toolNames := map[string]string{}
	for _, m := range req.Messages {
		switch m.Role {
		case chat.RoleSystem:
			if text := chat.TextFromContent(m.Content); text != "" {
				system = append(system, text)
			}
		case chat.RoleAssistant:
			for _, tc := range m.ToolCalls {
				toolNames[tc.ID] = tc.Function.Name
			}
			gReq.Contents = append(gReq.Contents, content{Role: "model", Parts: modelParts(m)})
		case chat.RoleTool:
			result := part{FunctionResponse: toolResult(m, toolNames[m.ToolCallID])}
			// Unlike the gemini provider: Vertex AI, behind the gateway, wants
			// every result of a turn's function calls in one content, where the
			// Gemini API also takes a content each.
			if n := len(gReq.Contents); n > 0 && onlyFunctionResponses(gReq.Contents[n-1]) {
				gReq.Contents[n-1].Parts = append(gReq.Contents[n-1].Parts, result)
				continue
			}
			gReq.Contents = append(gReq.Contents, content{Role: "user", Parts: []part{result}})
		case chat.RoleUser:
			gReq.Contents = append(gReq.Contents, content{Role: "user", Parts: contentParts(m.Content)})
		}
	}
	if len(system) > 0 {
		gReq.SystemInstruction = &content{Parts: []part{{Text: strings.Join(system, "\n\n")}}}
	}

	if len(req.Tools) > 0 {
		declarations := make([]functionDeclaration, len(req.Tools))
		for i, t := range req.Tools {
			declarations[i] = functionDeclaration{
				Name:                 t.Name,
				Description:          t.Description,
				ParametersJSONSchema: t.Parameters,
			}
		}
		gReq.Tools = []tool{{FunctionDeclarations: declarations}}
	}

	if rf := req.ResponseFormat; rf != nil && rf.Type == chat.ResponseFormatJSONSchema && rf.JSONSchema != nil {
		gReq.GenerationConfig.ResponseMimeType = "application/json"
		gReq.GenerationConfig.ResponseJSONSchema = rf.JSONSchema.Schema
	}

	// Sampling parameters are never forwarded: Gemini rejects the penalties
	// and is phasing out temperature and top_p.

	return gReq
}

// Gemini cannot switch thinking off; "MINIMAL" is its lowest level.
func thinkingLevel(effort chat.ReasoningEffort) string {
	if effort == chat.ReasoningEffortNone {
		return "MINIMAL"
	}
	return strings.ToUpper(string(effort))
}

// modelParts replays an assistant message in the order Gemini generates it:
// reasoning, answer text, function calls.
func modelParts(m chat.Message) []part {
	var parts []part
	if m.ReasoningContent != "" {
		parts = append(parts, part{Text: m.ReasoningContent, Thought: true})
	}
	parts = append(parts, contentParts(m.Content)...)
	for _, tc := range m.ToolCalls {
		parts = append(parts, part{FunctionCall: &functionCall{
			ID:   tc.ID,
			Name: tc.Function.Name,
			Args: arguments(tc.Function.Arguments),
		}})
	}
	if i := signedPart(parts); i >= 0 {
		parts[i].ThoughtSignature = m.ReasoningSignature
	}
	return parts
}

func toolResult(m chat.Message, toolName string) *functionResponse {
	result := &functionResponse{ID: m.ToolCallID, Name: toolName, Response: map[string]string{}}
	if text := chat.TextFromContent(m.Content); text != "" {
		result.Response["output"] = text
	}
	for _, p := range contentParts(m.Content) {
		if p.InlineData != nil {
			result.Parts = append(result.Parts, p)
		}
	}
	return result
}

// contentParts leaves out empty text parts: they would encode as a part
// without data.
func contentParts(parts []chat.ContentPart) []part {
	result := make([]part, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case chat.ContentPartText:
			if p.Text != "" {
				result = append(result, part{Text: p.Text})
			}
		case chat.ContentPartImage:
			result = append(result, part{InlineData: &inlineData{MimeType: p.MimeType, Data: p.Base64Data}})
		}
	}
	return result
}

// onlyFunctionResponses reports whether c is a user turn of tool results.
func onlyFunctionResponses(c content) bool {
	if c.Role != "user" || len(c.Parts) == 0 {
		return false
	}
	for _, p := range c.Parts {
		if p.FunctionResponse == nil {
			return false
		}
	}
	return true
}
