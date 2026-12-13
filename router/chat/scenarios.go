package chat

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mltheuser/ai-router/httpx"
	"github.com/mltheuser/ai-router/router"
)

// brindlemarkGuide is a large (>4096 token) original document about an
// invented nation, long enough for providers to cache it as a prompt prefix.
// Its invented facts cannot be answered from training data.
//
//go:embed resources/brindlemark_guide.md
var brindlemarkGuide string

//go:embed resources/apple.png
var appleImage []byte

var appleImageBase64 = base64.StdEncoding.EncodeToString(appleImage)

var scenarios = []router.Scenario[Model]{
	{Name: "multi_turn", Run: runMultiTurn},
	{Name: "vision", Applies: has(FeatureVision), Run: runVision},
	{Name: "structured_output", Applies: has(FeatureStructuredOutput), Run: runStructuredOutput},
	{
		Name:    "reasoning",
		Applies: has(FeatureReasoning),
		// High-effort reasoning can run well past the default budget.
		Timeout: 4 * time.Minute,
		Run:     runReasoning,
	},
	{
		Name:    "reasoning_replay",
		Applies: has(FeatureReasoning, FeatureTools),
		Timeout: 4 * time.Minute,
		Run:     runReasoningReplay,
	},
	{Name: "tool_calling", Applies: has(FeatureTools), Run: runToolCalling},
	{Name: "tool_result_vision", Applies: has(FeatureTools, FeatureVision), Run: runToolResultVision},
}

func has(features ...Feature) func(Model) bool {
	return func(m Model) bool { return m.Has(features...) }
}

func post(ctx context.Context, url string, req Request) (*Response, error) {
	return router.PostJSON[Response](ctx, url, req)
}

func baseRequest(m Model) Request {
	effort := ReasoningEffortNone
	if m.Has(FeatureReasoning) {
		effort = ReasoningEffortLow
	}
	return Request{Model: m.Model, ReasoningEffort: effort}
}

// runMultiTurn verifies multi-turn recall over a large document and observes
// prompt-cache reads.
func runMultiTurn(ctx context.Context, url string, m Model, res *router.Result) {
	temperature := 0.7
	messages := []Message{{Role: RoleUser, Content: TextContent(
		brindlemarkGuide + "\n\nUsing only the travel guide above, what is the capital city of Brindlemark? Answer concisely.")}}

	req := baseRequest(m)
	req.Temperature = &temperature
	req.Messages = messages
	resp, err := post(ctx, url, req)
	if err != nil {
		res.Fail("single turn chat", err.Error())
		return
	}
	if TextFromContent(resp.Message.Content) == "" {
		res.Fail("single turn chat", "response content is empty")
		return
	}
	res.Pass("single turn chat")

	messages = append(messages, resp.Message, Message{
		Role:    RoleUser,
		Content: TextContent("And which river runs through that city? Answer concisely."),
	})
	req.Messages = messages
	resp, err = post(ctx, url, req)
	if err != nil {
		res.Fail("multi-turn context recall", err.Error())
		return
	}
	content := TextFromContent(resp.Message.Content)
	if !strings.Contains(strings.ToLower(content), "quillsong") {
		res.Fail("multi-turn context recall", fmt.Sprintf("response did not contain 'Quillsong'. Response: %s", content))
		return
	}
	res.Pass("multi-turn context recall")

	// The repeated document prefix across the two turns should produce a cache read.
	if resp.Usage.CacheReadTokens > 0 {
		res.Pass(fmt.Sprintf("prompt cache read observed (%d tokens)", resp.Usage.CacheReadTokens))
	} else {
		res.Fail("prompt cache read", "no cache read observed — verify the provider/model supports prompt caching")
	}
}

// runVision verifies that the model can describe an image.
func runVision(ctx context.Context, url string, m Model, res *router.Result) {
	req := baseRequest(m)
	req.Messages = []Message{{
		Role: RoleUser,
		Content: []ContentPart{
			{Type: ContentPartText, Text: "What fruit do you see in the image? Be concise."},
			{Type: ContentPartImage, MimeType: "image/png", Base64Data: appleImageBase64},
		},
	}}
	resp, err := post(ctx, url, req)
	if err != nil {
		res.Fail("image description", err.Error())
		return
	}
	content := TextFromContent(resp.Message.Content)
	if !strings.Contains(strings.ToLower(content), "apple") {
		res.Fail("image description", fmt.Sprintf("response does not contain 'apple': %s", content))
		return
	}
	res.Pass("image description")
}

// runStructuredOutput verifies that the response follows a JSON schema.
func runStructuredOutput(ctx context.Context, url string, m Model, res *router.Result) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"location":    map[string]interface{}{"type": "string", "description": "the location"},
			"temperature": map[string]interface{}{"type": "number"},
			"unit":        map[string]interface{}{"type": "string", "enum": []string{"celsius", "fahrenheit"}},
		},
		"required":             []string{"location", "temperature", "unit"},
		"additionalProperties": false,
	}

	req := baseRequest(m)
	req.Messages = []Message{{Role: RoleUser, Content: TextContent("It is 25 degrees celsius in Paris.")}}
	req.ResponseFormat = &ResponseFormat{
		Type:       ResponseFormatJSONSchema,
		JSONSchema: &JSONSchema{Name: "weather_response", Schema: schema},
	}
	resp, err := post(ctx, url, req)
	if err != nil {
		res.Fail("structured JSON output", err.Error())
		return
	}

	content := TextFromContent(resp.Message.Content)
	var weather struct {
		Location    string  `json:"location"`
		Temperature float64 `json:"temperature"`
		Unit        string  `json:"unit"`
	}
	if err := json.Unmarshal([]byte(content), &weather); err != nil {
		res.Fail("structured JSON output", fmt.Sprintf("response is not the requested JSON: %v. Content: %s", err, content))
		return
	}
	if weather.Location == "" || weather.Unit == "" {
		res.Fail("structured JSON output", fmt.Sprintf("response misses required fields. Content: %s", content))
		return
	}
	res.Pass("structured JSON output")
}

// petPuzzle is a NOVEL constraint puzzle, not a canonical brain-teaser:
// models with adaptive thinking (e.g. Anthropic) answer famous problems
// without reasoning, whereas a puzzle they can't pattern-match to a memorized
// answer reliably engages thinking. Its one solution: Ana owns the cat, in
// house 3.
const petPuzzle = "Three friends - Ana, Ben, and Cy - each have a different pet (cat, dog, fish) and live in houses 1, 2, 3. " +
	"Ana is not in house 1. The dog owner is in house 2. Ben owns the fish. Cy is not in house 3. " +
	"Ana does not own the dog. Who owns the cat and in which house? "

func runReasoning(ctx context.Context, url string, m Model, res *router.Result) {
	messages := []Message{{Role: RoleUser, Content: TextContent(petPuzzle + "Reason step by step.")}}

	resp, err := post(ctx, url, Request{Model: m.Model, Messages: messages, ReasoningEffort: ReasoningEffortHigh})
	if err != nil {
		res.Fail("reasoning trace present", err.Error())
		return
	}
	if resp.Message.ReasoningContent == "" {
		res.Fail("reasoning trace present", fmt.Sprintf("expected reasoning content, got none. Content was: %s", TextFromContent(resp.Message.Content)))
		return
	}
	res.Pass("reasoning trace present")

	resp, err = post(ctx, url, Request{Model: m.Model, Messages: messages, ReasoningEffort: ReasoningEffortNone})
	var rejection *httpx.Error
	switch {
	case errors.As(err, &rejection) && rejection.StatusCode >= 400 && rejection.StatusCode < 500:
		res.Pass(fmt.Sprintf("reasoning off rejected by the provider: %s", rejection.Message))
	case err != nil:
		res.Fail("reasoning off", err.Error())
	case resp.Usage.ReasoningTokens > 0 || resp.Message.ReasoningContent != "":
		res.Fail("reasoning off", fmt.Sprintf("effort none still produced reasoning: %d reasoning tokens, %d characters of trace",
			resp.Usage.ReasoningTokens, len(resp.Message.ReasoningContent)))
	default:
		res.Pass("reasoning off")
	}
}

// runReasoningReplay verifies that a model gets its reasoning back within a
// tool loop. The same follow-up request is sent twice: with the assistant
// message as the router returned it, and with that message's provider state
// removed. Reasoning that reaches the model is part of the prompt, so the
// first request must count more prompt tokens than the second. Between the
// two, the router must refuse the message with a tool call cut out of it: the
// provider would replay that call from the state.
func runReasoningReplay(ctx context.Context, url string, m Model, res *router.Result) {
	messages := []Message{{Role: RoleUser, Content: TextContent(petPuzzle +
		"Work it out, then report the solution by calling the record_answer tool. " +
		"Once the tool has confirmed, reply with the single word: done.")}}
	req := Request{
		Model:           m.Model,
		Messages:        messages,
		ReasoningEffort: ReasoningEffortHigh,
		Tools: []ToolDefinition{{
			Name:        "record_answer",
			Description: "Record the solution of the puzzle",
			Parameters: map[string]interface{}{
				"type":     "object",
				"required": []string{"owner", "house"},
				"properties": map[string]interface{}{
					"owner": map[string]interface{}{"type": "string", "description": "Who owns the cat"},
					"house": map[string]interface{}{"type": "integer", "description": "The house the cat owner lives in"},
				},
			},
		}},
	}

	resp, err := post(ctx, url, req)
	if err != nil {
		res.Fail("reasoning before a tool call", err.Error())
		return
	}
	reasoned := resp.Usage.ReasoningTokens > 0 || resp.Message.ReasoningContent != ""
	if !reasoned || len(resp.Message.ToolCalls) == 0 {
		res.Fail("reasoning before a tool call", fmt.Sprintf(
			"expected reasoning and a tool call, got %d reasoning tokens, %d characters of trace and %d tool calls",
			resp.Usage.ReasoningTokens, len(resp.Message.ReasoningContent), len(resp.Message.ToolCalls)))
		return
	}
	res.Pass("reasoning before a tool call")

	// followUp answers the tool calls of the assistant message as given.
	followUp := func(assistant Message) (*Response, error) {
		req.Messages = append(slices.Clone(messages), assistant)
		for _, tc := range assistant.ToolCalls {
			req.Messages = append(req.Messages, Message{Role: RoleTool, Content: TextContent("recorded"), ToolCallID: tc.ID})
		}
		return post(ctx, url, req)
	}

	replayed, err := followUp(resp.Message)
	if err != nil {
		res.Fail("assistant message replayed as received", err.Error())
		return
	}
	res.Pass("assistant message replayed as received")

	cut := resp.Message
	cut.ToolCalls = cut.ToolCalls[:len(cut.ToolCalls)-1]
	_, err = followUp(cut)
	var refusal *httpx.Error
	switch {
	case err == nil:
		res.Fail("edited assistant message refused", "the request went through")
		return
	case !errors.As(err, &refusal) || refusal.Message != editedMessage(len(messages)).Message:
		res.Fail("edited assistant message refused", "refused, but not by the router's check: "+err.Error())
		return
	}
	res.Pass("edited assistant message refused")

	stateless := resp.Message
	stateless.ProviderState = nil
	forgotten, err := followUp(stateless)
	if err != nil {
		res.Fail("assistant message replayed without provider state", err.Error())
		return
	}

	with, without := replayed.Usage.PromptTokens, forgotten.Usage.PromptTokens
	if with <= without {
		res.Fail("reasoning reaches the model again", fmt.Sprintf(
			"the follow-up request counts %d prompt tokens with the assistant message's provider state and %d without it: "+
				"the model's reasoning is not replayed", with, without))
		return
	}
	res.Pass(fmt.Sprintf("reasoning reaches the model again (%d more prompt tokens)", with-without))
}

var arithmeticTools = []ToolDefinition{
	{Name: "add", Description: "Add two integers and return the sum", Parameters: twoIntegers},
	{Name: "multiply", Description: "Multiply two integers and return the product", Parameters: twoIntegers},
}

var twoIntegers = map[string]interface{}{
	"type":     "object",
	"required": []string{"a", "b"},
	"properties": map[string]interface{}{
		"a": map[string]interface{}{"type": "integer", "description": "First number"},
		"b": map[string]interface{}{"type": "integer", "description": "Second number"},
	},
}

// runToolCalling verifies single and parallel tool calling: the model invokes
// tools and incorporates their results.
func runToolCalling(ctx context.Context, url string, m Model, res *router.Result) {
	results := map[string]string{"add": "5", "multiply": "6"}

	// A parallel-capable model calls both tools at once.
	messages := []Message{{Role: RoleUser, Content: TextContent(
		"What is 2 + 3 and 2 * 3? You must use the add tool and the multiply tool to compute this.")}}
	req := baseRequest(m)
	req.Tools = arithmeticTools
	req.Messages = messages
	resp, err := post(ctx, url, req)
	if err != nil {
		res.Fail("tool invocation", err.Error())
		return
	}
	if resp.FinishReason != FinishReasonToolCalls || len(resp.Message.ToolCalls) == 0 {
		res.Fail("tool invocation", fmt.Sprintf("expected tool calls, got finish_reason '%s'", resp.FinishReason))
		return
	}

	called := map[string]bool{}
	for _, tc := range resp.Message.ToolCalls {
		called[tc.Function.Name] = true
	}
	switch {
	case called["add"] && called["multiply"]:
		res.Pass("parallel tool calling")
	case called["add"] || called["multiply"]:
		res.Fail("parallel tool calling", "the model called only one of the two tools at once")
	default:
		var names []string
		for _, tc := range resp.Message.ToolCalls {
			names = append(names, tc.Function.Name)
		}
		res.Fail("tool invocation", fmt.Sprintf("no known tool called; got %v", names))
		return
	}
	res.Pass("tool invocation")

	// Feed the results back. A model that calls the tools one at a time
	// needs a second round.
	for range 2 {
		messages = append(messages, resp.Message)
		for _, tc := range resp.Message.ToolCalls {
			if result, ok := results[tc.Function.Name]; ok {
				messages = append(messages, Message{Role: RoleTool, Content: TextContent(result), ToolCallID: tc.ID})
			}
		}
		req.Messages = messages
		resp, err = post(ctx, url, req)
		if err != nil {
			res.Fail("tool result incorporation", err.Error())
			return
		}
		if resp.FinishReason != FinishReasonToolCalls {
			break
		}
	}

	content := TextFromContent(resp.Message.Content)
	if !strings.Contains(content, "5") || !strings.Contains(content, "6") {
		res.Fail("tool result incorporation", fmt.Sprintf("final answer lacks the results 5 and 6. Response: %s", content))
		return
	}
	res.Pass("tool result incorporation")
}

// runToolResultVision verifies that an image inside a tool result reaches the
// model.
func runToolResultVision(ctx context.Context, url string, m Model, res *router.Result) {
	tools := []ToolDefinition{{
		Name:        "take_photo",
		Description: "Take a photo with the camera and return it as an image",
		Parameters:  map[string]interface{}{"type": "object", "properties": map[string]interface{}{}},
	}}

	// The question must not hint at the photo's content: asking "what fruit"
	// lets a model that never received the image guess "apple" and pass.
	messages := []Message{{Role: RoleUser, Content: TextContent(
		"Use the take_photo tool, then describe what the photo shows. Be concise.")}}
	req := baseRequest(m)
	req.Tools = tools
	req.Messages = messages
	resp, err := post(ctx, url, req)
	if err != nil {
		res.Fail("tool invocation", err.Error())
		return
	}
	if resp.FinishReason != FinishReasonToolCalls || len(resp.Message.ToolCalls) == 0 {
		res.Fail("tool invocation", fmt.Sprintf("expected a tool call, got finish_reason '%s'", resp.FinishReason))
		return
	}
	res.Pass("tool invocation")

	messages = append(messages, resp.Message)
	for _, tc := range resp.Message.ToolCalls {
		messages = append(messages, Message{
			Role: RoleTool,
			Content: []ContentPart{
				{Type: ContentPartText, Text: "Photo taken:"},
				{Type: ContentPartImage, MimeType: "image/png", Base64Data: appleImageBase64},
			},
			ToolCallID: tc.ID,
		})
	}
	req.Messages = messages
	resp, err = post(ctx, url, req)
	if err != nil {
		res.Fail("tool result image incorporation", err.Error())
		return
	}
	content := TextFromContent(resp.Message.Content)
	if !strings.Contains(strings.ToLower(content), "apple") {
		res.Fail("tool result image incorporation", fmt.Sprintf("response does not contain 'apple': %s", content))
		return
	}
	res.Pass("tool result image incorporation")
}
