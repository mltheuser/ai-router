// Package gitlab is the provider for GitLab's AI Gateway proxy, which serves
// Anthropic, OpenAI and Gemini models through a GitLab personal access token.
//
// The gateway forwards request and response bodies unchanged, so the chat
// mapping is a copy of the anthropic provider's (anthropic_*.go), the openai
// provider's (openai_*.go) and the gemini provider's (gemini_*.go; Gemini is
// reached through Vertex AI, which takes the same body without its store
// field), picked per model. What differs is around it:
// authentication goes through a short-lived token (see token.go), responses
// are streamed from the gateway to outlast a timeout in front of it (see
// stream.go), and the proxy has no models endpoint, so the served models are
// hard-coded (see models.go).
package gitlab

import (
	"context"
	"fmt"
	"sync"

	"github.com/mltheuser/ai-router/router"
	"github.com/mltheuser/ai-router/router/chat"
)

// Provider talks to the GitLab AI Gateway proxy.
type Provider struct {
	pat string

	// mu guards session, the cached gateway token and the client that sends it.
	mu      sync.Mutex
	session *session
}

// The use cases this provider serves.
var (
	_ chat.Provider = (*Provider)(nil)
)

// New creates a new GitLab provider with the given personal access token. It
// needs the api or ai_features scope.
func New(pat string) *Provider {
	return &Provider{pat: pat}
}

func (p *Provider) Name() string {
	return "gitlab"
}

func (p *Provider) Type() router.ProviderType {
	return router.Cloud
}

// Verify mints a gateway token, which takes a valid personal access token
// with access to Duo.
func (p *Provider) Verify(ctx context.Context) error {
	if _, err := p.client(ctx); err != nil {
		return fmt.Errorf("gitlab verification failed: %w", err)
	}
	return nil
}
