package chat

// Role identifies the author of a chat message.
type Role string

// Message roles.
const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// ReasoningEffort controls how much reasoning a model performs. A model that cannot honour the named
// level rejects the request, and that rejection is returned as is.
type ReasoningEffort string

// Reasoning effort levels.
const (
	ReasoningEffortNone   ReasoningEffort = "none"
	ReasoningEffortLow    ReasoningEffort = "low"
	ReasoningEffortMedium ReasoningEffort = "medium"
	ReasoningEffortHigh   ReasoningEffort = "high"
)

// FinishReason explains why the model stopped generating.
//
// The named constants cover the values the router produces directly, but the
// type is passthrough-friendly: providers may return any string and it is
// forwarded unchanged, so callers must not treat it as a closed set.
type FinishReason string

// Known finish reasons.
const (
	FinishReasonStop          FinishReason = "stop"
	FinishReasonToolCalls     FinishReason = "tool_calls"
	FinishReasonLength        FinishReason = "length"
	FinishReasonContentFilter FinishReason = "content_filter"
	FinishReasonError         FinishReason = "error"
)

// Request is the body of POST /v1/chat.
type Request struct {
	Model            string           `json:"model"`
	Messages         []Message        `json:"messages"`
	FrequencyPenalty *float64         `json:"frequency_penalty,omitempty"`
	MaxTokens        *int             `json:"max_tokens,omitempty"`
	PresencePenalty  *float64         `json:"presence_penalty,omitempty"`
	Temperature      *float64         `json:"temperature,omitempty"`
	TopP             *float64         `json:"top_p,omitempty"`
	ResponseFormat   *ResponseFormat  `json:"response_format,omitempty"`
	ReasoningEffort  ReasoningEffort  `json:"reasoning_effort"`
	Tools            []ToolDefinition `json:"tools,omitempty"`
}

// ResponseFormatType represents the type of response format.
type ResponseFormatType string

// Supported response format types.
const (
	ResponseFormatJSONSchema ResponseFormatType = "json_schema"
)

// ResponseFormat specifies the format of the model's response.
type ResponseFormat struct {
	Type       ResponseFormatType `json:"type"`
	JSONSchema *JSONSchema        `json:"json_schema"`
}

// JSONSchema defines the schema for structured JSON output.
type JSONSchema struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	Schema      map[string]interface{} `json:"schema,omitempty"`
}

// ToolDefinition describes a tool the model may call.
type ToolDefinition struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	Parameters  map[string]interface{} `json:"parameters,omitempty"`
}

// ToolCall is a tool invocation requested by the assistant. ID matches a tool
// result to its call.
type ToolCall struct {
	ID       string           `json:"id"`
	Function ToolCallFunction `json:"function"`
}

// ToolCallFunction is the function invocation inside a ToolCall.
type ToolCallFunction struct {
	Name      string                 `json:"name"`
	Arguments map[string]interface{} `json:"arguments"`
}

// ContentPartType discriminates content parts in a multimodal message.
type ContentPartType string

// Content part types for multimodal messages.
const (
	ContentPartText  ContentPartType = "text"
	ContentPartImage ContentPartType = "image"
)

// ContentPart is one piece of a multimodal message.
type ContentPart struct {
	Type       ContentPartType `json:"type"`
	Text       string          `json:"text,omitempty"`        // for type=text
	MimeType   string          `json:"mime_type,omitempty"`   // for type=image (e.g. "image/png", "image/jpeg", "image/webp", "image/gif")
	Base64Data string          `json:"base64_data,omitempty"` // for type=image (raw base64, no data-URI prefix)
}

// TextContent creates a text-only content slice (convenience for the common
// case). An empty text has no part: a message without text has empty content,
// never a text part that says nothing.
func TextContent(text string) []ContentPart {
	if text == "" {
		return []ContentPart{} // encodes as [], not null
	}
	return []ContentPart{{Type: ContentPartText, Text: text}}
}

// TextFromContent extracts and concatenates all text parts from content.
func TextFromContent(parts []ContentPart) string {
	var text string
	for _, p := range parts {
		if p.Type == ContentPartText {
			text += p.Text
		}
	}
	return text
}

// ImagesFromContent extracts all base64 image data strings from content.
func ImagesFromContent(parts []ContentPart) []string {
	var images []string
	for _, p := range parts {
		if p.Type == ContentPartImage {
			images = append(images, p.Base64Data)
		}
	}
	return images
}

// Message represents a message in a chat conversation.
// Different roles use different subsets of fields:
//   - user/system:  Role + Content (text-only or multimodal)
//   - assistant:    Role + Content (+ ReasoningContent, ReasoningSignature,
//     ToolCalls); Content is empty when the model wrote no text, e.g. when it
//     only calls tools
//   - tool:         Role + Content + ToolCallID
//
// An assistant message goes back into the conversation exactly as the router
// returned it: ReasoningSignature is the provider's opaque proof of the
// reasoning behind the message, and a provider may reject a conversation in
// which it is missing or altered.
type Message struct {
	Role               Role          `json:"role"`
	Content            []ContentPart `json:"content"`
	ReasoningContent   string        `json:"reasoning_content,omitempty"`
	ReasoningSignature string        `json:"reasoning_signature,omitempty"`
	ToolCalls          []ToolCall    `json:"tool_calls,omitempty"`   // assistant only
	ToolCallID         string        `json:"tool_call_id,omitempty"` // tool result only
}

// Response is the body of a successful POST /v1/chat response.
// Multi-completion is intentionally unsupported: a request yields a single message.
type Response struct {
	Model        string       `json:"model"`
	Message      Message      `json:"message"`
	FinishReason FinishReason `json:"finish_reason"`
	Usage        Usage        `json:"usage"`
}

// Usage reports the tokens a request consumed.
type Usage struct {
	// PromptTokens is the whole prompt, cached tokens included.
	PromptTokens int `json:"prompt_tokens"`
	// CompletionTokens is everything generated, reasoning tokens included.
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
	ReasoningTokens  int `json:"reasoning_tokens"`
	CacheReadTokens  int `json:"cache_read_tokens"`
}
