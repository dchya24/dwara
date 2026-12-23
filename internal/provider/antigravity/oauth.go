package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/dchya24/ai-gateway/internal/auth"
	"github.com/dchya24/ai-gateway/internal/store"
)

const (
	refreshLead   = 5 * time.Minute
	stateLifetime = 10 * time.Minute
)

var scopes = []string{
	"https://www.googleapis.com/auth/cloud-platform",
	"https://www.googleapis.com/auth/userinfo.email",
	"https://www.googleapis.com/auth/userinfo.profile",
	"https://www.googleapis.com/auth/cclog",
	"https://www.googleapis.com/auth/experimentsandconfigs",
}

type tokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
}

type connExtra struct {
	Email     string    `json:"email"`
	ProjectID string    `json:"project_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

var errNoClient = errors.New("set GATEWAY_ANTIGRAVITY_CLIENT_ID and GATEWAY_ANTIGRAVITY_CLIENT_SECRET to use Antigravity")

// AuthURL starts a sign-in and returns the Google URL to open.
func (s *Service) AuthURL() (string, string, error) {
	if s.cfg.ClientID == "" || s.cfg.ClientSecret == "" {
		return "", "", errNoClient
	}
	state := auth.RandomToken(24)
	s.mu.Lock()
	for k, exp := range s.pending {
		if time.Now().After(exp) {
			delete(s.pending, k)
		}
	}
	s.pending[state] = time.Now().Add(stateLifetime)
	s.mu.Unlock()
	q := url.Values{"client_id": {s.cfg.ClientID}, "response_type": {"code"}, "redirect_uri": {s.cfg.RedirectURI},
		"scope": {strings.Join(scopes, " ")}, "state": {state}, "access_type": {"offline"}, "prompt": {"consent"}}
	return s.cfg.AuthURL + "?" + q.Encode(), state, nil
}

type tokenReply struct {
	Access    string `json:"access_token"`
	Refresh   string `json:"refresh_token"`
	ExpiresIn int    `json:"expires_in"`
}

func (s *Service) token(ctx context.Context, form url.Values) (tokenReply, error) {
	var out tokenReply
	form.Set("client_id", s.cfg.ClientID)
	form.Set("client_secret", s.cfg.ClientSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	err = s.doJSON(req, &out)
	if err == nil && out.Access == "" {
		err = errors.New("token endpoint returned no access token")
	}
	return out, err
}

// project finds (or creates) the account's Code Assist project.
func (s *Service) project(ctx context.Context, access string) (string, error) {
	meta := map[string]any{"ideType": 9, "platform": 0, "pluginType": 2}
	var load struct {
		Project json.RawMessage `json:"cloudaicompanionProject"`
		Tiers   []struct {
			ID      string `json:"id"`
			Default bool   `json:"isDefault"`
		} `json:"allowedTiers"`
	}
	if err := s.post(ctx, s.cfg.ProjectBase+"/v1internal:loadCodeAssist", access, map[string]any{"metadata": meta}, &load); err != nil {
		return "", err
	}
	id := func(raw json.RawMessage) string {
		var str string
		var obj struct{ ID string }
		if json.Unmarshal(raw, &str) == nil {
			return str
		}
		_ = json.Unmarshal(raw, &obj)
		return obj.ID
	}
	if p := id(load.Project); p != "" {
		return p, nil
	}
	tier := "legacy-tier"
	for _, t := range load.Tiers {
		if t.Default && t.ID != "" {
			tier = t.ID
		}
	}
	for range 5 {
		var op struct {
			Done     bool `json:"done"`
			Response struct {
				Project json.RawMessage `json:"cloudaicompanionProject"`
			} `json:"response"`
		}
		if err := s.post(ctx, s.cfg.ProjectBase+"/v1internal:onboardUser", access, map[string]any{"tierId": tier, "metadata": meta}, &op); err != nil {
			return "", err
		}
		if op.Done {
			if p := id(op.Response.Project); p != "" {
				return p, nil
			}
			break
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
	return "", errors.New("could not determine the account's project id")
}

// Exchange finishes a sign-in from the pasted redirect URL and stores the account.
func (s *Service) Exchange(ctx context.Context, providerID int64, name, redirect string) (store.Connection, error) {
	var c store.Connection
	u, err := url.Parse(strings.TrimSpace(redirect))
	if err != nil {
		return c, &RequestError{errors.New("paste the full redirect URL")}
	}
	code, state := u.Query().Get("code"), u.Query().Get("state")
	s.mu.Lock()
	exp, ok := s.pending[state]
	delete(s.pending, state)
	s.mu.Unlock()
	if !ok || time.Now().After(exp) || code == "" {
		return c, &RequestError{errors.New("sign-in expired or URL is not from this sign-in; start again")}
	}
	p, err := s.st.GetProvider(ctx, providerID)
	if err != nil || p.Kind != Kind {
		return c, &RequestError{errors.New("not an Antigravity provider")}
	}
	tr, err := s.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {s.cfg.RedirectURI}})
	if err != nil {
		return c, err
	}
	if tr.Refresh == "" {
		return c, errors.New("google returned no refresh token; revoke the app's access and try again")
	}
	var info struct{ Email string }
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cfg.UserInfoURL+"?alt=json", nil); err == nil {
		req.Header.Set("Authorization", "Bearer "+tr.Access)
		_ = s.doJSON(req, &info)
	}
	project, err := s.project(ctx, tr.Access)
	if err != nil {
		return c, err
	}
	if name == "" {
		name = info.Email
	}
	if name == "" {
		name = "google account"
	}
	sec, _ := json.Marshal(tokens{tr.Access, tr.Refresh})
	extra, _ := json.Marshal(connExtra{Email: info.Email, ProjectID: project, ExpiresAt: time.Now().Add(time.Duration(tr.ExpiresIn) * time.Second)})
	c = store.Connection{ProviderID: providerID, Name: name, AuthType: "oauth", SecretEnc: s.box.Seal(sec), Priority: 100, Active: true, Extra: extra}
	return c, s.st.SaveConnection(ctx, &c)
}

func (s *Service) lock(id int64) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locks[id] == nil {
		s.locks[id] = &sync.Mutex{}
	}
	return s.locks[id]
}

// AccessToken returns a valid token, refreshing when forced or about to expire.
func (s *Service) AccessToken(ctx context.Context, id int64, force bool) (string, error) {
	before := time.Now()
	l := s.lock(id)
	l.Lock()
	defer l.Unlock()
	// Re-read: another request may have just refreshed.
	c, err := s.st.GetConnection(ctx, id)
	if err != nil {
		return "", err
	}
	plain, err := s.box.Open(c.SecretEnc)
	if err != nil {
		return "", errors.New("cannot decrypt the stored token (did GATEWAY_SECRET change?)")
	}
	var t tokens
	var x connExtra
	if err := json.Unmarshal(plain, &t); err != nil {
		return "", err
	}
	_ = json.Unmarshal(c.Extra, &x)
	// A forced refresh is skipped if someone refreshed while we waited.
	s.mu.Lock()
	refreshedMeanwhile := s.fresh[id].After(before)
	s.mu.Unlock()
	if time.Until(x.ExpiresAt) > refreshLead && (!force || refreshedMeanwhile) {
		return t.Access, nil
	}
	tr, err := s.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.Refresh}})
	if err != nil {
		return "", fmt.Errorf("token refresh: %w", err)
	}
	t.Access = tr.Access
	if tr.Refresh != "" {
		t.Refresh = tr.Refresh
	}
	x.ExpiresAt = time.Now().Add(time.Duration(tr.ExpiresIn) * time.Second)
	sec, _ := json.Marshal(t)
	extra, _ := json.Marshal(x)
	s.mu.Lock()
	s.fresh[id] = time.Now()
	s.mu.Unlock()
	return t.Access, s.st.SaveConnectionSecret(ctx, id, s.box.Seal(sec), extra)
}

func (s *Service) accounts(ctx context.Context) ([]store.Connection, error) {
	ps, err := s.st.ListProviders(ctx)
	if err != nil {
		return nil, err
	}
	var out []store.Connection
	for _, p := range ps {
		if p.Kind != Kind || !p.Active {
			continue
		}
		cs, err := s.st.ListConnections(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		for _, c := range cs {
			if c.Active && c.AuthType == "oauth" {
				out = append(out, c)
			}
		}
	}
	return out, nil
}

// spread sleeps a random moment so accounts are never hit all at once.
func spread(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(2*time.Second + rand.N(8*time.Second)):
		return true
	}
}

// Run refreshes tokens ahead of expiry and polls quota until ctx ends.
func (s *Service) Run(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for n := 0; ; n++ {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		cs, err := s.accounts(ctx)
		if err != nil {
			s.log.Warn("antigravity accounts", "err", err)
			continue
		}
		for _, c := range cs {
			var x connExtra
			_ = json.Unmarshal(c.Extra, &x)
			due, poll := time.Until(x.ExpiresAt) < 2*refreshLead, n%5 == 0
			if !due && !poll {
				continue
			}
			if !spread(ctx) {
				return
			}
			if _, err := s.AccessToken(ctx, c.ID, false); err != nil {
				s.log.Warn("antigravity refresh", "connection", c.ID, "err", err)
				continue
			}
			if poll {
				if err := s.PollQuota(ctx, c.ID); err != nil {
					s.log.Warn("antigravity quota", "connection", c.ID, "err", err)
				}
			}
		}
	}
}
