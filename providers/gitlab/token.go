package gitlab

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/mltheuser/ai-router/httpx"
)

const (
	gitlabURL  = "https://gitlab.com/api/v4"
	gatewayURL = "https://cloud.gitlab.com/ai/v1/proxy"

	// The Anthropic proxy requires this header; the others ignore it.
	anthropicVersion = "2023-06-01"

	// Cloudflare, in front of the gateway, blocks some default user agents.
	userAgent = "ai-router"

	// The gateway checks a token when the request arrives, so this covers
	// clock skew and the time a request takes to get there.
	renewBefore = 5 * time.Minute
)

// session is a gateway token, valid for an hour, and the client that sends it.
type session struct {
	client    *httpx.Client
	expiresAt time.Time
}

type directAccessResponse struct {
	Token     string            `json:"token"`
	ExpiresAt int64             `json:"expires_at"`
	Headers   map[string]string `json:"headers"`
}

// gateway reuses a token until shortly before it expires: minting one takes
// about a second and writes an audit event.
func (p *Provider) gateway(ctx context.Context) (*httpx.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.session != nil && time.Until(p.session.expiresAt) > renewBefore {
		return p.session.client, nil
	}
	s, err := p.mint(ctx)
	if err != nil {
		return nil, err
	}
	p.session = s
	return s.client, nil
}

func (p *Provider) mint(ctx context.Context) (*session, error) {
	gitlab := httpx.NewClient(gitlabURL,
		httpx.WithHeader("Authorization", "Bearer "+p.personalAccessToken),
		httpx.WithHeader("User-Agent", userAgent),
	)
	var minted directAccessResponse
	if err := gitlab.Post(ctx, "/ai/third_party_agents/direct_access", struct{}{}, &minted); err != nil {
		return nil, fmt.Errorf("minting a gateway token: %w", err)
	}
	if minted.Token == "" || minted.ExpiresAt == 0 {
		return nil, httpx.NewError(http.StatusBadGateway, "minting a gateway token: the response has no token or expiry")
	}
	expiresAt := time.Unix(minted.ExpiresAt, 0)
	if !expiresAt.After(time.Now()) {
		return nil, httpx.NewError(http.StatusBadGateway, "minting a gateway token: the token has already expired")
	}

	// The gateway enforces several of the returned headers.
	options := make([]httpx.Option, 0, len(minted.Headers)+3)
	for name, value := range minted.Headers {
		options = append(options, httpx.WithHeader(name, value))
	}
	options = append(options,
		httpx.WithHeader("Authorization", "Bearer "+minted.Token),
		httpx.WithHeader("anthropic-version", anthropicVersion),
		httpx.WithHeader("User-Agent", userAgent),
	)
	return &session{client: httpx.NewClient(gatewayURL, options...), expiresAt: expiresAt}, nil
}
