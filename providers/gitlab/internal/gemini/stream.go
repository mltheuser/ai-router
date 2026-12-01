package gemini

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/mltheuser/ai-router/httpx"
	"github.com/mltheuser/ai-router/providers/gitlab/internal/sse"
	"github.com/mltheuser/ai-router/router/chat"
)

type streamChunk struct {
	generateContentResponse
	Error json.RawMessage `json:"error"`
}

func Response(stream []byte) (*chat.Response, error) {
	resp := &generateContentResponse{}
	complete := false
	for data := range sse.Events(stream) {
		var chunk streamChunk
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
		return nil, sse.Incomplete()
	}
	return mapGenerateContentResponse(resp)
}

// appendStreamedPart joins a piece of text to the text before it, so the
// parts match a non-streamed response. A text's thought signature comes last,
// often on an empty piece of its own, and closes the part.
func appendStreamedPart(parts []part, p part) []part {
	if !isText(p) {
		return append(parts, p)
	}
	if p.Text == "" && p.ThoughtSignature == "" {
		return parts
	}
	if n := len(parts); n > 0 {
		last := &parts[n-1]
		if isText(*last) && last.Thought == p.Thought && last.ThoughtSignature == "" {
			last.Text += p.Text
			last.ThoughtSignature = p.ThoughtSignature
			return parts
		}
	}
	return append(parts, p)
}

func isText(p part) bool {
	return p.FunctionCall == nil && p.FunctionResponse == nil && p.InlineData == nil
}
