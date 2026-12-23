package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dchya24/dwara/internal/provider"
	"github.com/dchya24/dwara/internal/store"
)

var prefixRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func (s *Server) listProviders(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	ps, err := s.Store.ListProviders(r.Context())
	for i := range ps {
		ps[i].Headers = maskHeaders(ps[i].Headers)
	}
	return ps, err
}

const masked = "********"

// maskHeaders hides values that may carry credentials.
func maskHeaders(h map[string]string) map[string]string {
	out := map[string]string{}
	for k := range h {
		out[k] = masked
	}
	return out
}

func (s *Server) saveProvider(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	var in struct {
		Kind    string            `json:"kind"`
		Name    string            `json:"name"`
		Prefix  string            `json:"prefix"`
		BaseURL string            `json:"base_url"`
		Headers map[string]string `json:"headers"`
		Active  *bool             `json:"is_active"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	p := store.Provider{Active: true}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		if p, err = s.Store.GetProvider(r.Context(), id); err != nil {
			return nil, err
		}
	}
	switch in.Kind {
	case provider.KindOpenAI, provider.KindAnthropic:
		if err := provider.CheckBaseURL(in.BaseURL, s.AllowLocalUp); err != nil {
			return nil, bad(err.Error())
		}
	case provider.KindAntigravity:
		in.BaseURL = ""
	default:
		return nil, bad("kind must be openai, anthropic or antigravity")
	}
	if !prefixRe.MatchString(in.Prefix) || strings.TrimSpace(in.Name) == "" {
		return nil, bad("name and a lowercase prefix (a-z, 0-9, -, _) are required")
	}
	if p.ID != 0 && (in.Kind != p.Kind || origin(in.BaseURL) != origin(p.BaseURL)) {
		// Otherwise stored credentials would be sent to whatever host is typed.
		cs, err := s.Store.ListConnections(r.Context(), p.ID)
		if err != nil {
			return nil, err
		}
		kept := in.Headers == nil && len(p.Headers) > 0
		for _, v := range in.Headers {
			kept = kept || v == masked
		}
		if len(cs) > 0 || kept {
			return nil, bad("changing the kind or host requires deleting the connections and re-entering custom headers")
		}
	}
	for k, v := range in.Headers {
		if v == masked { // keep the stored value
			in.Headers[k] = p.Headers[k]
		}
	}
	p.Kind, p.Name, p.Prefix, p.BaseURL = in.Kind, in.Name, in.Prefix, in.BaseURL
	if in.Headers != nil {
		p.Headers = in.Headers
	}
	if in.Active != nil {
		p.Active = *in.Active
	}
	if err := s.Store.SaveProvider(r.Context(), &p); err != nil {
		return nil, err
	}
	p.Headers = maskHeaders(p.Headers)
	return p, nil
}

func (s *Server) deleteProvider(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return nil, s.Store.DeleteProvider(r.Context(), id)
}

func origin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// listUpstream fetches the model ids a connection can see; it doubles as a test.
func (s *Server) listUpstream(ctx context.Context, p store.Provider, c store.Connection) ([]string, error) {
	secret := ""
	if len(c.SecretEnc) > 0 {
		b, err := s.Box.Open(c.SecretEnc)
		if err != nil {
			return nil, fmt.Errorf("cannot decrypt the stored key (did DWARA_SECRET change?)")
		}
		secret = string(b)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := provider.NewRequest(ctx, p, secret, provider.OpModels, nil, http.Header{})
	if err != nil {
		return nil, err
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("upstream answered %s", resp.Status)
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("unexpected model list")
	}
	ids := []string{}
	for _, m := range out.Data {
		if m.ID != "" {
			ids = append(ids, m.ID)
		}
	}
	return ids, nil
}

func (s *Server) check(ctx context.Context, p store.Provider, c store.Connection) any {
	var err error
	if t := s.Testers[p.Kind]; t != nil {
		err = t(ctx, p, c)
	} else {
		_, err = s.listUpstream(ctx, p, c)
	}
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	return map[string]any{"ok": true}
}

func (s *Server) firstConnection(r *http.Request) (store.Provider, store.Connection, error) {
	id, err := pathID(r)
	if err != nil {
		return store.Provider{}, store.Connection{}, err
	}
	p, err := s.Store.GetProvider(r.Context(), id)
	if err != nil {
		return p, store.Connection{}, err
	}
	cs, err := s.Store.ListConnections(r.Context(), id)
	if err != nil {
		return p, store.Connection{}, err
	}
	for _, c := range cs {
		if c.Active {
			return p, c, nil
		}
	}
	return p, store.Connection{}, bad("add an active connection first")
}

func (s *Server) testProvider(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	p, c, err := s.firstConnection(r)
	if err != nil {
		return nil, err
	}
	return s.check(r.Context(), p, c), nil
}

func (s *Server) syncModels(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	p, c, err := s.firstConnection(r)
	if err != nil {
		return nil, err
	}
	if s.Testers[p.Kind] != nil {
		return nil, bad("this provider has no model listing; add models by hand")
	}
	ids, err := s.listUpstream(r.Context(), p, c)
	if err != nil {
		return nil, apiError{502, err.Error()}
	}
	return map[string]int{"synced": len(ids)}, s.Store.ReplaceSynced(r.Context(), p.ID, ids)
}

func (s *Server) upstreamModels(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	p, c, err := s.firstConnection(r)
	if err != nil {
		return nil, err
	}
	if s.Testers[p.Kind] != nil {
		return nil, bad("this provider has no model listing; add models by hand")
	}
	ids, err := s.listUpstream(r.Context(), p, c)
	if err != nil {
		return nil, apiError{502, err.Error()}
	}
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out, nil
}

// ---- connections ----

type connView struct {
	store.Connection
	SecretHint string `json:"secret_hint"`
}

func (s *Server) view(c store.Connection) connView {
	v := connView{Connection: c}
	if c.AuthType == "oauth" && len(c.SecretEnc) > 0 {
		v.SecretHint = "oauth"
	} else if b, err := s.Box.Open(c.SecretEnc); err == nil && len(b) > 0 {
		v.SecretHint = "****"
		if len(b) > 12 {
			v.SecretHint += string(b[len(b)-4:])
		}
	}
	return v
}

func (s *Server) listConnections(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	pid, _ := strconv.ParseInt(r.URL.Query().Get("provider_id"), 10, 64)
	cs, err := s.Store.ListConnections(r.Context(), pid)
	out := make([]connView, 0, len(cs))
	for _, c := range cs {
		out = append(out, s.view(c))
	}
	return out, err
}

func (s *Server) saveConnection(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	var in struct {
		ProviderID int64  `json:"provider_id"`
		Name       string `json:"name"`
		APIKey     string `json:"api_key"`
		Priority   *int   `json:"priority"`
		Active     *bool  `json:"is_active"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	c := store.Connection{ProviderID: in.ProviderID, AuthType: "apikey", Priority: 100, Active: true}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		if c, err = s.Store.GetConnection(r.Context(), id); err != nil {
			return nil, err
		}
	} else if _, err := s.Store.GetProvider(r.Context(), in.ProviderID); err != nil {
		return nil, bad("unknown provider")
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, bad("name is required")
	}
	c.Name = in.Name
	if in.APIKey != "" && c.AuthType == "apikey" {
		c.SecretEnc = s.Box.Seal([]byte(in.APIKey))
	}
	if in.Priority != nil {
		c.Priority = *in.Priority
	}
	if in.Active != nil {
		c.Active = *in.Active
	}
	if err := s.Store.SaveConnection(r.Context(), &c); err != nil {
		return nil, err
	}
	return s.view(c), nil
}

func (s *Server) deleteConnection(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return nil, s.Store.DeleteConnection(r.Context(), id)
}

func (s *Server) testConnection(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	c, err := s.Store.GetConnection(r.Context(), id)
	if err != nil {
		return nil, err
	}
	p, err := s.Store.GetProvider(r.Context(), c.ProviderID)
	if err != nil {
		return nil, err
	}
	return s.check(r.Context(), p, c), nil
}

func (s *Server) resetCooldown(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return nil, s.Store.ResetCooldown(r.Context(), id)
}

// ---- models, aliases, combos ----

func (s *Server) listModels(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	return s.Store.ListModels(r.Context())
}

func (s *Server) addModel(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	var m store.Model
	if err := decode(r, &m); err != nil {
		return nil, err
	}
	if m.ModelID == "" {
		return nil, bad("model_id is required")
	}
	m.Custom = true
	return nil, s.Store.AddModel(r.Context(), m)
}

func (s *Server) deleteModel(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return nil, s.Store.DeleteModel(r.Context(), id)
}

func (s *Server) addModelsBulk(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	var in struct {
		ProviderID int64    `json:"provider_id"`
		ModelIDs   []string `json:"model_ids"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if _, err := s.Store.GetProvider(r.Context(), in.ProviderID); err != nil {
		return nil, bad("unknown provider")
	}
	seen := map[string]struct{}{}
	ids := make([]string, 0, len(in.ModelIDs))
	for _, raw := range in.ModelIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, bad("at least one model_id is required")
	}
	n, err := s.Store.AddModels(r.Context(), in.ProviderID, ids)
	return map[string]int{"added": n}, err
}

func (s *Server) deleteModelsBulk(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if len(in.IDs) == 0 {
		return nil, bad("at least one model id is required")
	}
	n, err := s.Store.DeleteModels(r.Context(), in.IDs)
	return map[string]int{"deleted": n}, err
}

func (s *Server) listAliases(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	return s.Store.ListAliases(r.Context())
}

func (s *Server) setAlias(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	var a store.Alias
	if err := decode(r, &a); err != nil {
		return nil, err
	}
	if a.Alias == "" || a.Target == "" || a.Alias == a.Target {
		return nil, bad("alias and a different target are required")
	}
	return a, s.Store.SetAlias(r.Context(), a)
}

func (s *Server) deleteAlias(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	return nil, s.Store.DeleteAlias(r.Context(), r.PathValue("alias"))
}

func (s *Server) listCombos(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	return s.Store.ListCombos(r.Context())
}

func (s *Server) saveCombo(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	var c store.Combo
	if err := decode(r, &c); err != nil {
		return nil, err
	}
	c.ID = 0
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		c.ID = id
	}
	if c.Name == "" || len(c.Models) == 0 || (c.Strategy != "fallback" && c.Strategy != "round-robin") {
		return nil, bad("name, at least one model and a strategy (fallback or round-robin) are required")
	}
	for _, m := range c.Models {
		if _, err := s.Store.ComboByName(r.Context(), m); err == nil || m == c.Name {
			return nil, bad("a combo cannot contain another combo: " + m)
		}
	}
	c.StickyLimit = max(c.StickyLimit, 1)
	return c, s.Store.SaveCombo(r.Context(), &c)
}

func (s *Server) deleteCombo(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return nil, s.Store.DeleteCombo(r.Context(), id)
}
