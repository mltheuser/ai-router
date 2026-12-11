package gemini

import "github.com/mltheuser/ai-router/router/chat"

// stateFormat marks the provider state of a message the gateway generated,
// apart from the direct API's: reasoning state is bound to the account that
// produced it, and the gateway speaks from GitLab's.
const stateFormat = "gitlab/vertex"

// vertexRequest is the request as Vertex AI takes it: without the Gemini
// API's store field, which it rejects as unknown.
type vertexRequest struct {
	SystemInstruction *content         `json:"systemInstruction,omitempty"`
	Contents          []content        `json:"contents"`
	Tools             []tool           `json:"tools,omitempty"`
	GenerationConfig  generationConfig `json:"generationConfig"`
}

func Request(req *chat.Request) any {
	gReq := toGenerateContentRequest(req)
	return vertexRequest{
		SystemInstruction: gReq.SystemInstruction,
		Contents:          groupToolResults(gReq.Contents),
		Tools:             gReq.Tools,
		GenerationConfig:  gReq.GenerationConfig,
	}
}

// groupToolResults joins consecutive tool results into one content: Vertex AI
// wants every result of a turn's function calls together.
func groupToolResults(contents []content) []content {
	var grouped []content
	for _, c := range contents {
		if n := len(grouped); n > 0 && isToolResult(c) && isToolResult(grouped[n-1]) {
			grouped[n-1].Parts = append(grouped[n-1].Parts, c.Parts...)
			continue
		}
		grouped = append(grouped, c)
	}
	return grouped
}

func isToolResult(c content) bool {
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
