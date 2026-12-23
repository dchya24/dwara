// Package antigravity is the upstream for Google's Antigravity backend: OAuth,
// token refresh, generation and quota. The API is unofficial and may change;
// everything specific to it lives here and in format/gemini.
package antigravity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dchya24/ai-gateway/internal/auth"
	"github.com/dchya24/ai-gateway/internal/canon"
	"github.com/dchya24/ai-gateway/internal/crypt"
	"github.com/dchya24/ai-gateway/internal/format/gemini"
	"github.com/dchya24/ai-gateway/internal/store"
)

const Kind = "antigravity"

// Config holds what differs per deployment. The OAuth client is supplied by
// the operator; it is deliberately not shipped in the repository.
type Config struct {
	ClientID, ClientSecret string
	UserAgent              string
	RedirectURI            string
	// Endpoints, overridable for tests.
	AuthURL, TokenURL, UserInfoURL, APIBase, ProjectBase string
}

func (c Config) withDefaults() Config {
	def := func(p *string, v string) {
		if *p == "" {
			*p = v
		}
	}
	def(&c.UserAgent, "antigravity")
	def(&c.RedirectURI, "http://localhost:51121/oauth-callback")
	def(&c.AuthURL, "https://accounts.google.com/o/oauth2/v2/auth")
	def(&c.TokenURL, "https://oauth2.googleapis.com/token")
	def(&c.UserInfoURL, "https://www.googleapis.com/oauth2/v1/userinfo")
	def(&c.APIBase, "https://daily-cloudcode-pa.googleapis.com")
	def(&c.ProjectBase, "https://cloudcode-pa.googleapis.com")
	return c
}

type Service struct {
	cfg    Config
	st     store.Repository
	box    *crypt.Box
	client *http.Client
	log    *slog.Logger
	sigs   gemini.Signatures

	mu      sync.Mutex
	locks   map[int64]*sync.Mutex // one refresh at a time per account
	pending map[string]time.Time  // oauth state -> expiry
	turn    map[int64]int         // provider -> rotation counter
	fresh   map[int64]time.Time   // connection -> last refresh
}

func New(cfg Config, st store.Repository, box *crypt.Box, client *http.Client, log *slog.Logger) *Service {
	return &Service{cfg: cfg.withDefaults(), st: st, box: box, client: client, log: log,
		locks: map[int64]*sync.Mutex{}, pending: map[string]time.Time{}, turn: map[int64]int{}, fresh: map[int64]time.Time{}}
}

// ---- generation ----

type body struct {
	io.ReadCloser
	names map[string]string
}

const retryBudget = 15 * time.Second

var (
	transient  = regexp.MustCompile(`(?i)high\s+traffic|capacity|temporarily\s+unavailable|timeout|empty\s+response|terminated\s+due\s+to\s+error`)
	resetAfter = regexp.MustCompile(`reset after ((?:\d+h)?(?:\d+m)?(?:\d+s)?)`)
)

func newUUID() string {
	s := auth.TokenHash(auth.RandomToken(16))
	return fmt.Sprintf("%s-%s-4%s-a%s-%s", s[:8], s[8:12], s[13:16], s[17:20], s[20:32])
}

// Do sends a streaming generateContent call, retrying brief transient errors.
func (s *Service) Do(ctx context.Context, _ store.Provider, c store.Connection, token string, req *canon.Request) (*http.Response, error) {
	inner, names, err := gemini.Encode(req, &s.sigs)
	if err != nil {
		return nil, &RequestError{err}
	}
	var extra connExtra
	_ = json.Unmarshal(c.Extra, &extra)
	sessionID := "-" + strconv.FormatInt(c.ID*1_000_003+int64(len(req.System)), 10)
	inner["sessionId"] = sessionID
	payload, err := json.Marshal(map[string]any{
		"project": extra.ProjectID, "model": req.Model, "userAgent": "antigravity", "requestType": "agent",
		"requestId": "agent/" + newUUID(), "request": inner,
	})
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(retryBudget)
	for attempt := 0; ; attempt++ {
		hr, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.APIBase+"/v1internal:streamGenerateContent?alt=sse", bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		hr.Header.Set("Content-Type", "application/json")
		hr.Header.Set("Authorization", "Bearer "+token)
		hr.Header.Set("User-Agent", s.cfg.UserAgent)
		resp, err := s.client.Do(hr)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == 200 {
			resp.Header.Set("Content-Type", "text/event-stream")
			resp.Body = &body{resp.Body, names}
			return resp, nil
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewReader(b))
		// Google puts the reset time in the message; expose it as Retry-After.
		var wait time.Duration
		if m := resetAfter.FindSubmatch(b); m != nil {
			wait, _ = time.ParseDuration(string(m[1]))
		}
		if n, err := strconv.Atoi(resp.Header.Get("retry-after")); err == nil {
			wait = time.Duration(n) * time.Second
		}
		if wait > 0 {
			resp.Header.Set("Retry-After", strconv.Itoa(int(wait.Seconds())))
		}
		retriable := resp.StatusCode == 429 || resp.StatusCode >= 500 || transient.Match(b)
		if wait == 0 {
			wait = time.Second << min(attempt, 3)
		}
		if !retriable || wait > 10*time.Second || time.Now().Add(wait).After(deadline) {
			return resp, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

// DecodeStream reads a response body returned by Do.
func (s *Service) DecodeStream(r io.Reader, emit func(canon.Event) error) error {
	// The caller may wrap the body; read through the wrapper, but take the tool
	// names from the original.
	inner := r
	if u, ok := r.(interface{ Unwrap() io.Reader }); ok {
		inner = u.Unwrap()
	}
	b, ok := inner.(*body)
	if !ok {
		return errors.New("antigravity: unexpected response body")
	}
	return gemini.DecodeStream(r, b.names, &s.sigs, emit)
}

// RequestError marks a request that cannot be expressed for this upstream.
type RequestError struct{ error }

func (e *RequestError) ClientError() bool { return true }

func (s *Service) post(ctx context.Context, url, token string, in, out any) error {
	b, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", s.cfg.UserAgent)
	return s.doJSON(req, out)
}

func (s *Service) doJSON(req *http.Request, out any) error {
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s answered %s: %s", req.URL.Path, resp.Status, strings.TrimSpace(string(b[:min(len(b), 300)])))
	}
	return json.Unmarshal(b, out)
}
