package chat

import (
	"encoding/json"
	"testing"
)

// sealedReply is m as Handle returns it: an assistant message with provider
// state, sealed.
func sealedReply(t *testing.T, m Message) Message {
	t.Helper()
	state, err := NewProviderState("stub", []string{"native"})
	if err != nil {
		t.Fatal(err)
	}
	m.Role = RoleAssistant
	m.ProviderState = state
	if err := m.seal(); err != nil {
		t.Fatal(err)
	}
	return m
}

// throughClient is m as the router reads it in a client's next request. The
// client holds the message as loose JSON, and rewrite, when given, changes
// that copy before it goes back.
func throughClient(t *testing.T, m Message, rewrite func(held map[string]any)) Message {
	t.Helper()
	sent, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var held map[string]any
	if err := json.Unmarshal(sent, &held); err != nil {
		t.Fatal(err)
	}
	if rewrite != nil {
		rewrite(held)
	}
	returned, err := json.Marshal(held)
	if err != nil {
		t.Fatal(err)
	}
	var back Message
	if err := json.Unmarshal(returned, &back); err != nil {
		t.Fatal(err)
	}
	return back
}

// toolCalls are two calls with arguments in the Go types a provider may build
// them from, which JSON carries less exactly: an integer beyond float64
// precision, a number that keeps its decimal point, and no arguments at all.
func toolCalls() []ToolCall {
	return []ToolCall{
		{ID: "call_1", Function: ToolCallFunction{Name: "add", Arguments: map[string]interface{}{
			"exact":   int64(9007199254740993),
			"decimal": json.Number("2.0"),
			"float":   1.5,
			"text":    "<a & b>",
		}}},
		{ID: "call_2", Function: ToolCallFunction{Name: "now"}},
	}
}

func TestUntouchedReplyIsNotEdited(t *testing.T) {
	replies := map[string]Message{
		"text":                 {Content: TextContent("hello")},
		"text and tool calls":  {Content: TextContent("hello"), ToolCalls: toolCalls()},
		"tool calls, no text":  {Content: TextContent(""), ToolCalls: toolCalls()},
		"tool calls, no parts": {ToolCalls: toolCalls()},
		"empty text part":      {Content: []ContentPart{{Type: ContentPartText}}},
	}
	// A client may write out what the router omits.
	explicitDefaults := func(held map[string]any) {
		if _, ok := held["tool_calls"]; !ok {
			held["tool_calls"] = []any{}
		}
		held["reasoning_content"] = ""
	}

	for name, reply := range replies {
		t.Run(name, func(t *testing.T) {
			reply = sealedReply(t, reply)
			if throughClient(t, reply, nil).edited() {
				t.Error("the reply sent back as received reads as edited")
			}
			if throughClient(t, reply, explicitDefaults).edited() {
				t.Error("the reply sent back with its omitted fields written out reads as edited")
			}
			var turn []string
			if !reply.NativeTurn("stub", &turn) || len(turn) != 1 || turn[0] != "native" {
				t.Errorf("the sealed state no longer yields the provider's turn, got %v", turn)
			}
		})
	}
}

func TestEdited(t *testing.T) {
	tests := []struct {
		name    string
		rewrite func(held map[string]any)
		want    bool
	}{
		{"tool call cut", func(held map[string]any) {
			held["tool_calls"] = held["tool_calls"].([]any)[:1]
		}, true},
		{"tool call argument changed", func(held map[string]any) {
			function := held["tool_calls"].([]any)[0].(map[string]any)["function"].(map[string]any)
			function["arguments"].(map[string]any)["float"] = 2.5
		}, true},
		{"text changed", func(held map[string]any) {
			held["content"] = []any{map[string]any{"type": "text", "text": "goodbye"}}
		}, true},
		// Reasoning content is for display; no provider replays from it.
		{"reasoning content dropped", func(held map[string]any) {
			delete(held, "reasoning_content")
		}, false},
		// Without state the message is one the client wrote.
		{"provider state removed", func(held map[string]any) {
			delete(held, "provider_state")
		}, false},
		{"text changed under state without a seal", func(held map[string]any) {
			delete(held["provider_state"].(map[string]any), "seal")
			held["content"] = []any{map[string]any{"type": "text", "text": "goodbye"}}
		}, false},
	}

	reply := sealedReply(t, Message{
		Content:          TextContent("hello"),
		ReasoningContent: "thinking",
		ToolCalls:        toolCalls(),
	})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := throughClient(t, reply, tt.rewrite).edited(); got != tt.want {
				t.Errorf("edited() = %v, want %v", got, tt.want)
			}
		})
	}
}
