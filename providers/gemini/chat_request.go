package gemini

import (
	"strings"

	"github.com/mltheuser/ai-router/router/chat"
)

type generateContentRequest struct {
	// Store is always false: it keeps conversations out of the project's request log.
	Store             bool             `json:"store"`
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
	ThinkingLevel   string `json:"thinkingLevel,omitempty"`
	ThinkingBudget  *int   `json:"thinkingBudget,omitempty"`
	IncludeThoughts bool   `json:"includeThoughts"`
}

func toGenerateContentRequest(req *chat.Request) *generateContentRequest {
	gReq := &generateContentRequest{
		Store: false,
		GenerationConfig: generationConfig{
			ThinkingConfig:  thinkingFor(req.ReasoningEffort),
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

func thinkingFor(effort chat.ReasoningEffort) thinkingConfig {
	// MINIMAL still allows reasoning. A zero budget requests none.
	if effort == chat.ReasoningEffortNone {
		return thinkingConfig{ThinkingBudget: new(int)}
	}
	return thinkingConfig{ThinkingLevel: strings.ToUpper(string(effort)), IncludeThoughts: true}
}

// modelParts replays an assistant message as Gemini generated it: thought
// signatures sit on the parts they came on, and Gemini rejects the current
// turn's function calls without them. A message Gemini did not generate has
// no signatures, so its first function call carries the one that skips that
// validation.
func modelParts(m chat.Message) []part {
	var parts []part
	if m.NativeTurn(stateFormat, &parts) {
		return parts
	}
	parts = contentParts(m.Content)
	for i, tc := range m.ToolCalls {
		call := part{FunctionCall: &functionCall{
			ID:   tc.ID,
			Name: tc.Function.Name,
			Args: arguments(tc.Function.Arguments),
		}}
		if i == 0 {
			call.ThoughtSignature = unsignedFunctionCall
		}
		parts = append(parts, call)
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
