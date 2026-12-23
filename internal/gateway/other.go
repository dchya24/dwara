package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/dchya24/ai-gateway/internal/format/anthropic"
	"github.com/dchya24/ai-gateway/internal/format/openai"
	"github.com/dchya24/ai-gateway/internal/provider"
	"github.com/dchya24/ai-gateway/internal/router"
	"github.com/dchya24/ai-gateway/internal/store"
)

// ModelNames lists every name a client may request: combos, aliases and
// prefix/model entries of active providers.
func ModelNames(ctx context.Context, st store.Repository) ([]string, error) {
	providers, err1 := st.ListProviders(ctx)
	models, err2 := st.ListModels(ctx)
	combos, err3 := st.ListCombos(ctx)
	aliases, err4 := st.ListAliases(ctx)
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		return nil, err
	}
	ids := []string{}
	for _, x := range combos {
		ids = append(ids, x.Name)
	}
	for _, a := range aliases {
		ids = append(ids, a.Alias)
	}
	for _, p := range providers {
		for _, m := range models {
			if p.Active && m.ProviderID == p.ID {
				ids = append(ids, p.Prefix+"/"+m.ModelID)
			}
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

func (s *Server) models(w http.ResponseWriter, r *http.Request, c *call) {
	ids, err := ModelNames(r.Context(), s.Store)
	if err != nil {
		writeError(w, c.format, 500, "internal error")
		return
	}
	data := []any{}
	for _, id := range ids {
		if c.allows(id) {
			data = append(data, map[string]any{"id": id, "object": "model", "type": "model", "display_name": id, "created": 0, "owned_by": "ai-gateway"})
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data, "has_more": false})
}

// simple runs a non-streaming pass-through operation against targets of one kind.
func (s *Server) simple(ctx context.Context, c *call, targets []router.Target, op string, hdr http.Header) (*chosen, *failure) {
	return s.dispatch(ctx, targets, func(ctx context.Context, t router.Target, _ store.Connection, secret string) (*http.Response, error) {
		body, err := withModel(c.body, t.Model, false)
		if err != nil {
			return nil, &clientError{err}
		}
		req, err := provider.NewRequest(ctx, t.Provider, secret, op, body, hdr)
		if err != nil {
			return nil, err
		}
		return s.Client.Do(req)
	})
}

func only(targets []router.Target, kind string) []router.Target {
	return slices.DeleteFunc(slices.Clone(targets), func(t router.Target) bool { return t.Provider.Kind != kind })
}

func (s *Server) embeddings(w http.ResponseWriter, r *http.Request, c *call) {
	start := time.Now()
	h, targets, ok := s.resolve(w, r, c)
	if !ok {
		return
	}
	if targets = only(targets, provider.KindOpenAI); len(targets) == 0 {
		writeError(w, c.format, 400, "embeddings are only supported on OpenAI-compatible providers")
		return
	}
	rec := Record{Time: start, KeyID: c.key.ID, UserID: c.key.UserID, Model: h.Model, Endpoint: r.URL.Path, ClientFormat: string(c.format)}
	defer func() {
		rec.Latency = time.Since(start)
		if s.Record != nil {
			s.Record(rec)
		}
	}()
	got, fail := s.simple(r.Context(), c, targets, provider.OpEmbeddings, nil)
	if fail != nil {
		rec.Status, rec.Error = fail.status, fail.msg
		writeError(w, c.format, fail.status, fail.msg)
		return
	}
	defer got.resp.Body.Close()
	rec.ProviderID, rec.ConnID, rec.Status = got.target.Provider.ID, got.conn.ID, 200
	b, err := io.ReadAll(got.resp.Body)
	if err != nil {
		rec.Status, rec.Error = 502, err.Error()
		writeError(w, c.format, 502, "upstream read failed")
		return
	}
	if u, ok := openai.ParseUsage(b); ok {
		rec.In = u.Input
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}

// countTokens proxies to Anthropic upstreams and estimates otherwise.
func (s *Server) countTokens(w http.ResponseWriter, r *http.Request, c *call) {
	_, targets, ok := s.resolve(w, r, c)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if t := only(targets, provider.KindAnthropic); len(t) > 0 && targets[0].Provider.Kind == provider.KindAnthropic {
		if got, fail := s.simple(r.Context(), c, t, provider.OpCountTokens, r.Header); fail == nil {
			defer got.resp.Body.Close()
			io.Copy(w, got.resp.Body)
			return
		}
	}
	req, err := anthropic.DecodeRequest(c.body)
	if err != nil {
		writeError(w, c.format, 400, err.Error())
		return
	}
	json.NewEncoder(w).Encode(map[string]int{"input_tokens": anthropic.Estimate(req)})
}
