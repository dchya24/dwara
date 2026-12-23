package admin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/dchya24/ai-gateway/internal/store"
	"github.com/dchya24/ai-gateway/internal/usage"
)

var ranges = map[string]time.Duration{"24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour, "90d": 90 * 24 * time.Hour, "365d": 365 * 24 * time.Hour}

// filter builds the query scope; viewers are always pinned to themselves.
func (s *Server) filter(r *http.Request, p Principal) (store.UsageFilter, string) {
	q := r.URL.Query()
	rng := q.Get("range")
	if ranges[rng] == 0 {
		rng = "24h"
	}
	n := func(k string) int64 { v, _ := strconv.ParseInt(q.Get(k), 10, 64); return v }
	f := store.UsageFilter{UserID: p.scope(), KeyID: n("key_id"), ProviderID: n("provider_id"), Model: q.Get("model"), Since: time.Now().Add(-ranges[rng])}
	// A range longer than the event retention comes from the daily totals.
	ret := usage.DefaultRetention
	if v, err := s.Store.Setting(r.Context(), "retention"); err == nil {
		_ = json.Unmarshal([]byte(v), &ret)
	}
	f.Daily = rng != "24h" && ranges[rng] > time.Duration(ret.EventDays)*24*time.Hour
	return f, rng
}

func (s *Server) usageSummary(_ http.ResponseWriter, r *http.Request, p Principal) (any, error) {
	f, _ := s.filter(r, p)
	t, err := s.Store.Aggregate(r.Context(), f, "")
	if err != nil || len(t) == 0 {
		return store.UsageTotals{}, err
	}
	return t[0], nil
}

func (s *Server) grouped(r *http.Request, p Principal, group string) (any, error) {
	f, rng := s.filter(r, p)
	if group == "" {
		group = "day"
		if rng == "24h" {
			group = "hour"
		}
	}
	return s.Store.Aggregate(r.Context(), f, group)
}

func (s *Server) usageChart(_ http.ResponseWriter, r *http.Request, p Principal) (any, error) {
	return s.grouped(r, p, "")
}

func (s *Server) usageByModel(_ http.ResponseWriter, r *http.Request, p Principal) (any, error) {
	return s.grouped(r, p, "model")
}

func (s *Server) usageByKey(_ http.ResponseWriter, r *http.Request, p Principal) (any, error) {
	return s.grouped(r, p, "key")
}

func (s *Server) usageHistory(_ http.ResponseWriter, r *http.Request, p Principal) (any, error) {
	f, _ := s.filter(r, p)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	return s.Store.History(r.Context(), f, limit, max(offset, 0))
}

func (s *Server) usageDetail(_ http.ResponseWriter, r *http.Request, p Principal) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	e, err := s.Store.Detail(r.Context(), id)
	if err == nil && !p.Admin() && e.UserID != p.User.ID {
		err = store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	req, err1 := usage.Decompress(e.ReqBody)
	resp, err2 := usage.Decompress(e.RespBody)
	if err1 != nil || err2 != nil {
		return nil, fmt.Errorf("corrupt request detail %d", id)
	}
	return map[string]any{"event": e, "request_body": req, "response_body": resp}, nil
}

func (s *Server) listPrices(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	return s.Store.ListPrices(r.Context())
}

func (s *Server) setPrice(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	var p store.Price
	if err := decode(r, &p); err != nil {
		return nil, err
	}
	if p.Model == "" || p.In < 0 || p.Out < 0 || p.CacheRead < 0 || p.CacheWrite < 0 {
		return nil, bad("model and non-negative prices are required")
	}
	return p, s.Store.SetPrice(r.Context(), p)
}

func (s *Server) deletePrice(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	return nil, s.Store.DeletePrice(r.Context(), r.PathValue("model"))
}

type settings struct {
	Retention usage.Retention `json:"retention"`
}

func (s *Server) getSettings(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	out := settings{Retention: usage.DefaultRetention}
	if v, err := s.Store.Setting(r.Context(), "retention"); err == nil {
		_ = json.Unmarshal([]byte(v), &out.Retention)
	}
	return out, nil
}

func (s *Server) putSettings(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	var in settings
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Retention.DetailDays < 1 || in.Retention.EventDays < 1 {
		return nil, bad("retention must be at least 1 day")
	}
	b, _ := json.Marshal(in.Retention)
	return in, s.Store.SetSetting(r.Context(), "retention", string(b))
}

// logStream sends the log backlog and then live lines as SSE.
func (s *Server) logStream(w http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	backlog, live, cancel := s.Ring.Subscribe()
	defer cancel()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	rc := http.NewResponseController(w)
	send := func(line string) bool {
		_, err := fmt.Fprintf(w, "data: %s\n\n", line)
		return err == nil && rc.Flush() == nil
	}
	for _, l := range backlog {
		if !send(l) {
			return handled, nil
		}
	}
	_ = rc.Flush()
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return handled, nil
		case l := <-live:
			if !send(l) {
				return handled, nil
			}
		case <-tick.C:
			fmt.Fprint(w, ": ping\n\n")
			if rc.Flush() != nil {
				return handled, nil
			}
		}
	}
}
