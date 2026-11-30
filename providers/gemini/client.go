package gemini

import "github.com/mltheuser/ai-router/httpx"

const baseURL = "https://generativelanguage.googleapis.com/v1"

func newClient(apiKey string) *httpx.Client {
	return httpx.NewClient(baseURL, httpx.WithHeader("x-goog-api-key", apiKey))
}
