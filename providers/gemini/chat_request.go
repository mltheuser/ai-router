package gemini

import (
	"strings"

	"github.com/mltheuser/ai-router/router/chat"
)

type interactionRequest struct {
	Model string `json:"model"`
	// Store is always false: every request replays the full history.
	Store             bool             `json:"store"`
	SystemInstruction string           `json:"system_instruction,omitempty"`
	Input             []interface{}    `json:"input"`
	Tools             []functionTool   `json:"tools,omitempty"`
	GenerationConfig  generationConfig `json:"generation_config"`
	ResponseFormat    *responseFormat  `json:"response_format,omitempty"`
}

type generationConfig struct {
	ThinkingLevel     string `json:"thinking_level"`
	ThinkingSummaries string `json:"thinking_summaries"`
	MaxOutputTokens   *int   `json:"max_output_tokens,omitempty"`
}

type functionTool struct {
	Type        string                 `json:"type"`
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	Parameters  map[string]interface{} `json:"parameters,omitempty"`
}

type responseFormat struct {
	Type     string                 `json:"type"`
	MimeType string                 `json:"mime_type"`
	Schema   map[string]interface{} `json:"schema,omitempty"`
}

type contentStep struct {
	Type    string         `json:"type"`
	Content []contentBlock `json:"content"`
}

// contentBlock has Text set for type text, MimeType and Data for type image.
type contentBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	Data     string `json:"data,omitempty"`
}

type thoughtStep struct {
	Type      string         `json:"type"`
	Signature string         `json:"signature"`
	Summary   []contentBlock `json:"summary,omitempty"`
}

type functionCallStep struct {
	Type      string                 `json:"type"`
	ID        string                 `json:"id"`
	Name      string                 `json:"name"`
	Arguments map[string]interface{} `json:"arguments"`
}

type functionResultStep struct {
	Type   string         `json:"type"`
	CallID string         `json:"call_id"`
	Name   string         `json:"name"`
	Result []contentBlock `json:"result"`
}

// toInteractionRequest turns the shared messages into Gemini's flat list of
// steps, in which reasoning, text, tool calls and tool results are steps of
// their own.
func toInteractionRequest(req *chat.Request) *interactionRequest {
	gReq := &interactionRequest{
		Model: req.Model,
		Store: false,
		GenerationConfig: generationConfig{
			ThinkingLevel:     thinkingLevel(req.ReasoningEffort),
			ThinkingSummaries: "auto",
			MaxOutputTokens:   req.MaxTokens,
		},
	}

	var system []string
	// A function_result must name its tool, which a shared tool message does not.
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
			gReq.Input = append(gReq.Input, assistantSteps(m)...)
		case chat.RoleTool:
			gReq.Input = append(gReq.Input, functionResultStep{
				Type:   "function_result",
				CallID: m.ToolCallID,
				Name:   toolNames[m.ToolCallID],
				Result: contentBlocks(m.Content),
			})
		case chat.RoleUser:
			gReq.Input = append(gReq.Input, contentStep{Type: "user_input", Content: contentBlocks(m.Content)})
		}
	}
	gReq.SystemInstruction = strings.Join(system, "\n\n")

	for _, t := range req.Tools {
		gReq.Tools = append(gReq.Tools, functionTool{
			Type:        "function",
			Name:        t.Name,
			Description: t.Description,
			Parameters:  t.Parameters,
		})
	}

	if rf := req.ResponseFormat; rf != nil && rf.Type == chat.ResponseFormatJSONSchema && rf.JSONSchema != nil {
		gReq.ResponseFormat = &responseFormat{
			Type:     "text",
			MimeType: "application/json",
			Schema:   rf.JSONSchema.Schema,
		}
	}

	// Sampling parameters are never forwarded: Gemini rejects the penalties
	// and is phasing out temperature and top_p.

	return gReq
}

// Gemini cannot switch thinking off; "minimal" is its lowest level.
func thinkingLevel(effort chat.ReasoningEffort) string {
	if effort == chat.ReasoningEffortNone {
		return "minimal"
	}
	return string(effort)
}

// assistantSteps replays a message in the order Gemini generated it. Gemini
// rejects the current turn's tool calls unless its signed thought precedes them.
func assistantSteps(m chat.Message) []interface{} {
	var steps []interface{}
	if m.ReasoningSignature != "" {
		steps = append(steps, thoughtStep{
			Type:      "thought",
			Signature: m.ReasoningSignature,
			Summary:   textBlocks(m.ReasoningContent),
		})
	}
	if text := chat.TextFromContent(m.Content); text != "" {
		steps = append(steps, contentStep{Type: "model_output", Content: textBlocks(text)})
	}
	for _, tc := range m.ToolCalls {
		args := tc.Function.Arguments
		if args == nil {
			args = map[string]interface{}{}
		}
		steps = append(steps, functionCallStep{
			Type:      "function_call",
			ID:        tc.ID,
			Name:      tc.Function.Name,
			Arguments: args,
		})
	}
	return steps
}

func textBlocks(text string) []contentBlock {
	if text == "" {
		return nil
	}
	return []contentBlock{{Type: "text", Text: text}}
}

// contentBlocks leaves out empty text parts: Gemini rejects them.
func contentBlocks(parts []chat.ContentPart) []contentBlock {
	blocks := make([]contentBlock, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case chat.ContentPartText:
			if p.Text != "" {
				blocks = append(blocks, contentBlock{Type: "text", Text: p.Text})
			}
		case chat.ContentPartImage:
			blocks = append(blocks, contentBlock{Type: "image", MimeType: p.MimeType, Data: p.Base64Data})
		}
	}
	return blocks
}
