package provider

import (
	"bytes"
	"context"
	"net/http"
	"strings"

	"github.com/dchya24/ai-gateway/internal/store"
)

const (
	KindOpenAI      = "openai"
	KindAnthropic   = "anthropic"
	KindAntigravity = "antigravity"

	OpChat        = "chat" // the provider's native generation endpoint
	OpEmbeddings  = "embeddings"
	OpCountTokens = "count_tokens"
	OpModels      = "models"
)

func endpoint(p store.Provider, op string) string {
	base := strings.TrimRight(p.BaseURL, "/")
	if p.Kind == KindAnthropic {
		base = strings.TrimSuffix(base, "/v1") + "/v1"
		switch op {
		case OpCountTokens:
			return base + "/messages/count_tokens"
		case OpModels:
			return base + "/models?limit=1000"
		}
		return base + "/messages"
	}
	switch op {
	case OpEmbeddings:
		return base + "/embeddings"
	case OpModels:
		return base + "/models"
	}
	return base + "/chat/completions"
}

// NewRequest builds an authenticated upstream request. extra holds client
// headers that may be forwarded (anthropic-version / anthropic-beta).
func NewRequest(ctx context.Context, p store.Provider, secret, op string, body []byte, extra http.Header) (*http.Request, error) {
	method := http.MethodPost
	if op == OpModels {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint(p, op), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.Kind == KindAnthropic {
		req.Header.Set("x-api-key", secret)
		req.Header.Set("anthropic-version", "2023-06-01")
		for _, h := range []string{"anthropic-version", "anthropic-beta"} {
			if v := extra.Get(h); v != "" {
				req.Header.Set(h, v)
			}
		}
	} else if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	for k, v := range p.Headers {
		req.Header.Set(k, v)
	}
	return req, nil
}
