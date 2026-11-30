package gitlab

import (
	"context"

	"github.com/mltheuser/ai-router/httpx"
	"github.com/mltheuser/ai-router/router/chat"
)

// content is one turn of a generateContent conversation, in a request and in
// a response alike.
type content struct {
	Role  string `json:"role,omitempty"`
	Parts []part `json:"parts"`
}

// part holds one of Text, InlineData, FunctionCall or FunctionResponse.
// Thought marks Text as a reasoning summary.
type part struct {
	Text             string            `json:"text,omitempty"`
	Thought          bool              `json:"thought,omitempty"`
	ThoughtSignature string            `json:"thoughtSignature,omitempty"`
	InlineData       *inlineData       `json:"inlineData,omitempty"`
	FunctionCall     *functionCall     `json:"functionCall,omitempty"`
	FunctionResponse *functionResponse `json:"functionResponse,omitempty"`
}

type inlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type functionCall struct {
	ID   string                 `json:"id"`
	Name string                 `json:"name"`
	Args map[string]interface{} `json:"args"`
}

// functionResponse carries a tool result's text in Response and its images
// in Parts.
type functionResponse struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Response map[string]string `json:"response"`
	Parts    []part            `json:"parts,omitempty"`
}

func chatGemini(ctx context.Context, client *httpx.Client, req *chat.Request) (*chat.Response, error) {
	gReq := toGenerateContentRequest(req)

	// Streamed to outlast Cloudflare's timeout; see gemini_stream.go.
	gResp, err := postGenerateContent(ctx, client, req.Model, gReq)
	if err != nil {
		return nil, err
	}

	return mapGenerateContentResponse(gResp)
}

// signedPart is the index of the part that carries a model turn's thought
// signature: its first function call, or else its last answer text. Gemini
// rejects the current turn's function calls when the signature sits elsewhere.
func signedPart(parts []part) int {
	lastText := -1
	for i, p := range parts {
		switch {
		case p.FunctionCall != nil:
			return i
		case p.Text != "" && !p.Thought:
			lastText = i
		}
	}
	return lastText
}

// arguments are a JSON object on both sides, never null.
func arguments(args map[string]interface{}) map[string]interface{} {
	if args == nil {
		return map[string]interface{}{}
	}
	return args
}
