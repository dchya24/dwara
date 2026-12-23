// Package router resolves model names to upstream targets and picks accounts,
// applying cooldowns, backoff and per-model locks.
package router

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dchya24/ai-gateway/internal/store"
)

var ErrUnknownModel = errors.New("unknown model")

type Target struct {
	Provider store.Provider
	Model    string // upstream model id
}

type Router struct {
	st store.Repository

	// Order, when set for a provider kind, reorders its usable accounts.
	Order map[string]func(ctx context.Context, providerID int64, model string, c []store.Connection) []store.Connection

	mu sync.Mutex
	rr map[int64]int // combo id -> requests served (round-robin)
}

func New(st store.Repository) *Router { return &Router{st: st, rr: map[int64]int{}} }

const maxAliasDepth = 5

func (r *Router) alias(ctx context.Context, name string) (string, error) {
	for range maxAliasDepth {
		t, err := r.st.AliasTarget(ctx, name)
		if errors.Is(err, store.ErrNotFound) {
			return name, nil
		}
		if err != nil {
			return "", err
		}
		name = t
	}
	return "", fmt.Errorf("%w: alias loop at %q", ErrUnknownModel, name)
}

func (r *Router) direct(ctx context.Context, name string) (Target, error) {
	prefix, model, ok := strings.Cut(name, "/")
	if !ok || model == "" {
		return Target{}, fmt.Errorf("%w: %q (use alias, combo or prefix/model)", ErrUnknownModel, name)
	}
	p, err := r.st.ProviderByPrefix(ctx, prefix)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !p.Active) {
		return Target{}, fmt.Errorf("%w: no active provider with prefix %q", ErrUnknownModel, prefix)
	}
	if err != nil {
		return Target{}, err
	}
	return Target{Provider: p, Model: model}, nil
}

// Resolve returns the ordered targets to try: alias -> combo -> prefix/model.
func (r *Router) Resolve(ctx context.Context, name string) ([]Target, error) {
	name, err := r.alias(ctx, name)
	if err != nil {
		return nil, err
	}
	combo, err := r.st.ComboByName(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		t, err := r.direct(ctx, name)
		if err != nil {
			return nil, err
		}
		return []Target{t}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Target
	for _, m := range combo.Models {
		// Combos may reference aliases but never other combos.
		n, err := r.alias(ctx, m)
		if err != nil {
			continue
		}
		if t, err := r.direct(ctx, n); err == nil {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: combo %q has no usable target", ErrUnknownModel, name)
	}
	if combo.Strategy == "round-robin" {
		r.mu.Lock()
		n := r.rr[combo.ID]
		r.rr[combo.ID] = n + 1
		r.mu.Unlock()
		start := (n / max(combo.StickyLimit, 1)) % len(out)
		out = append(out[start:len(out):len(out)], out[:start]...)
	}
	return out, nil
}

// Connections lists usable accounts for a target, best first. When none are
// usable, retryAt is the earliest time one becomes available.
func (r *Router) Connections(ctx context.Context, t Target) (out []store.Connection, retryAt time.Time, err error) {
	all, err := r.st.ListConnections(ctx, t.Provider.ID)
	if err != nil {
		return nil, retryAt, err
	}
	locks, err := r.st.LockedConnections(ctx, t.Model)
	if err != nil {
		return nil, retryAt, err
	}
	now := time.Now()
	for _, c := range all {
		if !c.Active {
			continue
		}
		until := c.CooldownUntil
		if l := locks[c.ID]; l.After(until) {
			until = l
		}
		if until.After(now) {
			if retryAt.IsZero() || until.Before(retryAt) {
				retryAt = until
			}
			continue
		}
		out = append(out, c)
	}
	if order := r.Order[t.Provider.Kind]; order != nil {
		out = order(ctx, t.Provider.ID, t.Model, out)
	}
	return out, retryAt, nil
}

// Fail records an upstream failure and returns what was decided.
func (r *Router) Fail(ctx context.Context, c store.Connection, model string, status int, body string, retryAfter time.Duration) Verdict {
	v := Classify(status, body, retryAfter, c.BackoffLevel)
	if v.Cooldown <= 0 {
		return v
	}
	until := time.Now().Add(v.Cooldown)
	msg := fmt.Sprintf("%d: %s", status, truncate(body, 300))
	if v.ModelOnly {
		_ = r.st.LockModel(ctx, c.ID, model, until)
		_ = r.st.SaveConnectionState(ctx, c.ID, v.Level, c.CooldownUntil, msg)
	} else {
		_ = r.st.SaveConnectionState(ctx, c.ID, v.Level, until, msg)
	}
	return v
}

// Succeed resets backoff after a working request.
func (r *Router) Succeed(ctx context.Context, c store.Connection) {
	if c.BackoffLevel > 0 || c.LastError != "" {
		_ = r.st.SaveConnectionState(ctx, c.ID, 0, time.Time{}, "")
	}
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
