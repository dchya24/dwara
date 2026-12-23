package gateway

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dchya24/ai-gateway/internal/router"
	"github.com/dchya24/ai-gateway/internal/store"
)

const errorBodyCap = 64 << 10

// attempt performs one upstream call for a target and account.
type attempt func(ctx context.Context, t router.Target, c store.Connection, secret string) (*http.Response, error)

type chosen struct {
	resp   *http.Response
	target router.Target
	conn   store.Connection
}

type failure struct {
	status     int
	msg        string
	retryAfter time.Duration
}

func retryAfter(h http.Header) time.Duration {
	v := h.Get("retry-after")
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return time.Until(t)
	}
	return 0
}

// dispatch walks targets and accounts until one answers 2xx. Fallback only
// happens here, i.e. before any byte reaches the client.
func (s *Server) dispatch(ctx context.Context, targets []router.Target, do attempt) (*chosen, *failure) {
	last := &failure{status: 503, msg: "no upstream account available"}
	for _, t := range targets {
		conns, retryAt, err := s.Router.Connections(ctx, t)
		if err != nil {
			s.Log.Error("list connections", "err", err)
			return nil, &failure{status: 500, msg: "internal error"}
		}
		if len(conns) == 0 && !retryAt.IsZero() {
			last = &failure{status: 429, msg: "all accounts for " + t.Provider.Prefix + " are cooling down", retryAfter: time.Until(retryAt)}
		}
	accounts:
		for _, c := range conns {
			refreshed := false
			for {
				secret, err := s.Secret(ctx, t.Provider, c, refreshed)
				var resp *http.Response
				if err == nil {
					resp, err = do(ctx, t, c, secret)
				}
				if ctx.Err() != nil {
					return nil, &failure{status: 499, msg: "client cancelled"}
				}
				var bad *clientError
				if errors.As(err, &bad) {
					// This request cannot be expressed for this upstream.
					last = &failure{status: 400, msg: bad.Error()}
					break accounts
				}
				if err != nil {
					s.Log.Warn("upstream request failed", "provider", t.Provider.Prefix, "connection", c.ID, "err", err)
					last = &failure{status: 502, msg: "upstream request failed"}
					s.Router.Fail(ctx, c, t.Model, 0, err.Error(), 0)
					continue accounts
				}
				if resp.StatusCode < 300 {
					s.Router.Succeed(ctx, c)
					resp.Body = idleGuard(resp.Body, upstreamIdle)
					return &chosen{resp: resp, target: t, conn: c}, nil
				}
				b, _ := io.ReadAll(io.LimitReader(resp.Body, errorBodyCap))
				resp.Body.Close()
				if resp.StatusCode == 401 && c.AuthType == "oauth" && !refreshed {
					refreshed = true
					continue
				}
				msg := upstreamMessage(b, resp.Status)
				if secret != "" {
					msg = strings.ReplaceAll(msg, secret, "***")
				}
				ra := retryAfter(resp.Header)
				v := s.Router.Fail(ctx, c, t.Model, resp.StatusCode, msg, ra)
				status := resp.StatusCode
				if status == 401 || status == 403 || status < 400 {
					status = 502 // the upstream credential failed, not the client's
				}
				last = &failure{status: status, msg: msg, retryAfter: ra}
				s.Log.Warn("upstream error", "provider", t.Provider.Prefix, "connection", c.ID, "status", resp.StatusCode, "cooldown", v.Cooldown.String())
				if v.Cooldown == 0 {
					break accounts // the request itself is at fault
				}
				continue accounts
			}
		}
	}
	return nil, last
}

type clientError struct{ error }
