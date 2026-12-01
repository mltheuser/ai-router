// Package gitlab is the provider for GitLab's AI Gateway, which proxies the
// Anthropic, OpenAI and Gemini APIs for a GitLab personal access token.
//
// The gateway forwards request and response bodies unchanged, so each API is
// spoken with a snapshot of its own provider's mapping: the chat_*.go files
// in internal/<vendor>, copied from providers/<vendor> and never edited here.
package gitlab

import (
	"context"
	"fmt"
	"sync"

	"github.com/mltheuser/ai-router/router"
	"github.com/mltheuser/ai-router/router/chat"
)

type Provider struct {
	personalAccessToken string

	mu      sync.Mutex
	session *session
}

var _ chat.Provider = (*Provider)(nil)

// New takes a personal access token with the api or ai_features scope.
func New(personalAccessToken string) *Provider {
	return &Provider{personalAccessToken: personalAccessToken}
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
	if _, err := p.gateway(ctx); err != nil {
		return fmt.Errorf("gitlab verification failed: %w", err)
	}
	return nil
}
