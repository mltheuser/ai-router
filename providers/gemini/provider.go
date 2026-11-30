// Package gemini is the provider for the Google Gemini cloud API.
package gemini

import (
	"context"
	"fmt"

	"github.com/mltheuser/ai-router/httpx"
	"github.com/mltheuser/ai-router/router"
	"github.com/mltheuser/ai-router/router/chat"
)

type Provider struct {
	client *httpx.Client
}

var _ chat.Provider = (*Provider)(nil)

func New(apiKey string) *Provider {
	return &Provider{client: newClient(apiKey)}
}

func (p *Provider) Name() string {
	return "gemini"
}

func (p *Provider) Type() router.ProviderType {
	return router.Cloud
}

// Verify lists models: Gemini has no endpoint that only checks the key.
func (p *Provider) Verify(ctx context.Context) error {
	var resp modelsResponse
	if err := p.client.Get(ctx, "/models?pageSize=1", &resp); err != nil {
		return fmt.Errorf("gemini verification failed: %w", err)
	}
	return nil
}
