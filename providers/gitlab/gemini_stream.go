package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/mltheuser/ai-router/httpx"
)

// geminiStreamChunk is one server-sent event of a streamed generateContent
// response: a partial response, or an error.
type geminiStreamChunk struct {
	generateContentResponse
	Error json.RawMessage `json:"error"`
}

// postGenerateContent sends gReq to the Vertex AI proxy as a stream and
// returns the response its chunks add up to. Vertex AI takes the project and
// location in the path; the gateway replaces both with its own.
func postGenerateContent(ctx context.Context, client *httpx.Client, model string, gReq *generateContentRequest) (*generateContentResponse, error) {
	path := "/vertex-ai/v1/projects/ai-router/locations/global/publishers/google/models/" +
		url.PathEscape(model) + ":streamGenerateContent?alt=sse"
	body, err := client.PostBytes(ctx, path, gReq)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, cutOff()
	}
	if err != nil {
		return nil, err
	}

	resp := &generateContentResponse{}
	complete := false
	for data := range events(body) {
		var chunk geminiStreamChunk
		if err := json.Unmarshal(data, &chunk); err != nil {
			return nil, fmt.Errorf("parsing stream chunk: %w", err)
		}
		if len(chunk.Error) > 0 {
			return nil, httpx.NewError(http.StatusBadGateway, fmt.Sprintf("API error (in stream): %s", chunk.Error))
		}

		if chunk.ModelVersion != "" {
			resp.ModelVersion = chunk.ModelVersion
		}
		// Every chunk carries the usage so far; the last one has the totals.
		if chunk.UsageMetadata != (usageMetadata{}) {
			resp.UsageMetadata = chunk.UsageMetadata
		}
		if chunk.PromptFeedback.BlockReason != "" {
			resp.PromptFeedback = chunk.PromptFeedback
			complete = true
		}
		if len(chunk.Candidates) == 0 {
			continue
		}
		c := chunk.Candidates[0]
		if len(resp.Candidates) == 0 {
			resp.Candidates = []candidate{{Content: content{Role: c.Content.Role}}}
		}
		got := &resp.Candidates[0]
		for _, p := range c.Content.Parts {
			got.Content.Parts = appendStreamedPart(got.Content.Parts, p)
		}
		if c.FinishReason != "" {
			got.FinishReason = c.FinishReason
			complete = true
		}
	}

	if !complete {
		return nil, cutOff()
	}
	return resp, nil
}

// appendStreamedPart adds a streamed part, joining text to the text before it
// so the parts match a non-streamed response. A text, reasoning or answer,
// arrives in pieces, and its thought signature comes last, often on an empty
// piece of its own.
func appendStreamedPart(parts []part, p part) []part {
	isText := p.FunctionCall == nil && p.FunctionResponse == nil && p.InlineData == nil
	if !isText {
		return append(parts, p)
	}
	if p.Text == "" && p.ThoughtSignature == "" {
		return parts
	}
	if n := len(parts); n > 0 {
		last := &parts[n-1]
		lastIsText := last.FunctionCall == nil && last.FunctionResponse == nil && last.InlineData == nil
		// A signature closes a part: nothing joins it after that.
		if lastIsText && last.Thought == p.Thought && last.ThoughtSignature == "" {
			last.Text += p.Text
			last.ThoughtSignature = p.ThoughtSignature
			return parts
		}
	}
	return append(parts, p)
}
