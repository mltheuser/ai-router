package chat

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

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
//   - assistant:    Role + Content (+ ReasoningContent, ProviderState,
//     ToolCalls); Content is empty when the model wrote no text, e.g. when it
//     only calls tools
//   - tool:         Role + Content + ToolCallID
//
// An assistant message goes back into the conversation exactly as the router
// returned it, never edited. ProviderState is the provider's record of the
// message as its API generated it, reasoning included, and the provider
// replays the message from it: a model continues from its earlier reasoning
// only when it gets that back unchanged. The other fields say the same in
// the shared format, and a provider relies on the two agreeing: the router
// seals the state to the message's content and tool calls, and refuses a
// request that carries the state with other content or tool calls.
// ReasoningContent is the readable part of the reasoning, for display. An
// assistant message a client writes itself has no ProviderState.
type Message struct {
	Role             Role            `json:"role"`
	Content          []ContentPart   `json:"content"`
	ReasoningContent string          `json:"reasoning_content,omitempty"`
	ProviderState    json.RawMessage `json:"provider_state,omitempty"`
	ToolCalls        []ToolCall      `json:"tool_calls,omitempty"`   // assistant only
	ToolCallID       string          `json:"tool_call_id,omitempty"` // tool result only
}

// providerState is what Message.ProviderState holds.
type providerState struct {
	// Format names the upstream API that generated Turn, in its wire format.
	Format string          `json:"format"`
	Turn   json.RawMessage `json:"turn"`
	// Seal is the fingerprint of the message's content and tool calls as the
	// router returned them.
	Seal string `json:"seal,omitempty"`
}

// sealedFields is what a seal covers: the fields that say in the shared
// format what the state says in the provider's. A missing list and an empty
// one read the same.
type sealedFields struct {
	Content   []ContentPart `json:"content,omitempty"`
	ToolCalls []ToolCall    `json:"tool_calls,omitempty"`
}

// NewProviderState is the ProviderState of an assistant message: turn, what
// the named upstream API generated and wants back, in its wire format.
func NewProviderState(format string, turn any) (json.RawMessage, error) {
	raw, err := json.Marshal(turn)
	if err != nil {
		return nil, fmt.Errorf("recording the %s message: %w", format, err)
	}
	return json.Marshal(providerState{Format: format, Turn: raw})
}

// NativeTurn decodes into turn what NewProviderState recorded of the message
// for the named upstream API. It reports false for a message that API did
// not generate: one a client wrote, or one of another API, whose state means
// nothing here.
func (m Message) NativeTurn(format string, turn any) bool {
	var state providerState
	if json.Unmarshal(m.ProviderState, &state) != nil || state.Format != format {
		return false
	}
	return json.Unmarshal(state.Turn, turn) == nil
}

// seal fits the message's ProviderState to its content and tool calls as they
// are now. A message without state has nothing to seal.
func (m *Message) seal() error {
	if len(m.ProviderState) == 0 {
		return nil
	}
	var state providerState
	if err := json.Unmarshal(m.ProviderState, &state); err != nil {
		return fmt.Errorf("sealing the message's provider state: %w", err)
	}
	seal, err := m.fingerprint()
	if err != nil {
		return err
	}
	state.Seal = seal
	m.ProviderState, err = json.Marshal(state)
	return err
}

// edited reports whether the message's content or tool calls are no longer
// what its ProviderState was sealed to. State without a seal fits any message.
func (m Message) edited() bool {
	var state providerState
	if json.Unmarshal(m.ProviderState, &state) != nil || state.Seal == "" {
		return false
	}
	fingerprint, err := m.fingerprint()
	return err != nil || fingerprint != state.Seal
}

// fingerprint hashes the message's sealed fields. It hashes them as they read
// once decoded from JSON, which is how a client's copy arrives: a message
// sent back untouched then has the fingerprint it left with, however the
// provider built it.
func (m Message) fingerprint() (string, error) {
	sent, err := json.Marshal(sealedFields{m.Content, m.ToolCalls})
	if err != nil {
		return "", fmt.Errorf("fingerprinting the message: %w", err)
	}
	var arrived sealedFields
	if err := json.Unmarshal(sent, &arrived); err != nil {
		return "", fmt.Errorf("fingerprinting the message: %w", err)
	}
	read, err := json.Marshal(arrived)
	if err != nil {
		return "", fmt.Errorf("fingerprinting the message: %w", err)
	}
	sum := sha256.Sum256(read)
	return hex.EncodeToString(sum[:]), nil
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
