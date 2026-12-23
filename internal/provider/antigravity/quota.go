package antigravity

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/dchya24/ai-gateway/internal/store"
)

// PollQuota stores the remaining fraction per model for one account.
func (s *Service) PollQuota(ctx context.Context, connID int64) error {
	token, err := s.AccessToken(ctx, connID, false)
	if err != nil {
		return err
	}
	c, err := s.st.GetConnection(ctx, connID)
	if err != nil {
		return err
	}
	var x connExtra
	_ = json.Unmarshal(c.Extra, &x)
	var out struct {
		Models map[string]struct {
			Quota *struct {
				Remaining float64 `json:"remainingFraction"`
				Reset     string  `json:"resetTime"`
			} `json:"quotaInfo"`
			Internal bool `json:"isInternal"`
		} `json:"models"`
	}
	in := map[string]any{}
	if x.ProjectID != "" {
		in["project"] = x.ProjectID
	}
	if err := s.post(ctx, s.cfg.APIBase+"/v1internal:fetchAvailableModels", token, in, &out); err != nil {
		return err
	}
	var rows []store.Quota
	for name, m := range out.Models {
		if m.Quota == nil || m.Internal {
			continue
		}
		reset, _ := time.Parse(time.RFC3339, m.Quota.Reset)
		rows = append(rows, store.Quota{Group: name, Remaining: m.Quota.Remaining, ResetAt: reset})
	}
	return s.st.ReplaceQuota(ctx, connID, rows)
}

// PollAll refreshes every account now, one after another.
func (s *Service) PollAll(ctx context.Context) error {
	cs, err := s.accounts(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, c := range cs {
		errs = append(errs, s.PollQuota(ctx, c.ID))
	}
	return errors.Join(errs...)
}

const reserve = 0.15 // accounts below this are used only when nothing better exists

// Order rotates between accounts of equal priority, preferring those with
// quota left for the model and skipping exhausted ones.
func (s *Service) Order(ctx context.Context, providerID int64, model string, conns []store.Connection) []store.Connection {
	if len(conns) < 2 {
		return conns
	}
	quota, err := s.st.ListQuota(ctx)
	if err != nil {
		s.log.Warn("quota lookup", "err", err)
	}
	left := map[int64]float64{}
	for _, q := range quota {
		if q.Group == model && (q.ResetAt.IsZero() || q.ResetAt.After(time.Now())) {
			left[q.ConnID] = q.Remaining
		}
	}
	class := func(c store.Connection) int {
		r, known := left[c.ID]
		switch {
		case !known || r >= reserve:
			return 0
		case r > 0:
			return 1
		}
		return 2
	}
	s.mu.Lock()
	n := s.turn[providerID]
	s.turn[providerID] = n + 1
	s.mu.Unlock()
	out := slices.Clone(conns)
	// Rotate first, then stable-sort: equal ranks keep the rotated order.
	k := n % len(out)
	out = append(out[k:], out[:k]...)
	slices.SortStableFunc(out, func(a, b store.Connection) int {
		return cmp.Or(cmp.Compare(class(a), class(b)), cmp.Compare(a.Priority, b.Priority))
	})
	return out
}
