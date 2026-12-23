// Package app wires every component into one HTTP handler.
package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/dchya24/ai-gateway/internal/admin"
	"github.com/dchya24/ai-gateway/internal/auth"
	"github.com/dchya24/ai-gateway/internal/config"
	"github.com/dchya24/ai-gateway/internal/crypt"
	"github.com/dchya24/ai-gateway/internal/gateway"
	"github.com/dchya24/ai-gateway/internal/obs"
	"github.com/dchya24/ai-gateway/internal/provider"
	"github.com/dchya24/ai-gateway/internal/provider/antigravity"
	"github.com/dchya24/ai-gateway/internal/router"
	"github.com/dchya24/ai-gateway/internal/store"
	"github.com/dchya24/ai-gateway/internal/usage"
)

type App struct {
	Handler  http.Handler
	Recorder *usage.Recorder
}

// override lets tests point Antigravity at a fake upstream.
var override func(*antigravity.Config)

// New builds the application. Background jobs stop when ctx ends.
func New(ctx context.Context, cfg *config.Config, st store.Repository, log *slog.Logger, ring *obs.Ring, version string, dist fs.FS) (*App, error) {
	box, err := crypt.New(cfg.Secret)
	if err != nil {
		return nil, err
	}
	proxies, err := auth.ParseProxies(cfg.TrustedProxies)
	if err != nil {
		return nil, fmt.Errorf("GATEWAY_TRUSTED_PROXIES: %w", err)
	}
	if s, ok := st.(interface{ SetSealer(store.Sealer) }); ok {
		s.SetSealer(box)
	}
	client := provider.NewClient(cfg.AllowLocalUp)
	rec := usage.New(st, log)
	go rec.RunRetention(ctx)

	agCfg := antigravity.Config{ClientID: cfg.AntigravityClientID, ClientSecret: cfg.AntigravityClientSecret, UserAgent: cfg.AntigravityUserAgent}
	if override != nil {
		override(&agCfg)
	}
	ag := antigravity.New(agCfg, st, box, client, log)
	go ag.Run(ctx)
	rt := router.New(st)
	rt.Order = map[string]func(context.Context, int64, string, []store.Connection) []store.Connection{antigravity.Kind: ag.Order}

	gw := gateway.New(gateway.Options{Log: log, Version: version, Store: st, Router: rt, Box: box,
		Client: client, MaxBody: cfg.MaxBodyBytes, Record: rec.Record,
		KeyMaxConcurrent: cfg.KeyMaxConcurrent, KeyRatePerMinute: cfg.KeyRatePerMinute,
		Backends: map[string]gateway.Backend{antigravity.Kind: ag},
		Secret: func(ctx context.Context, _ store.Provider, c store.Connection, force bool) (string, error) {
			if c.AuthType == "oauth" {
				return ag.AccessToken(ctx, c.ID, force)
			}
			if len(c.SecretEnc) == 0 {
				return "", nil
			}
			b, err := box.Open(c.SecretEnc)
			return string(b), err
		}})
	adm := admin.New(admin.Options{Log: log, Store: st, Box: box, Client: client, Ring: ring, Proxies: proxies,
		AdminToken: cfg.AdminToken, AllowLocalUp: cfg.AllowLocalUp,
		Testers: map[string]func(context.Context, store.Provider, store.Connection) error{
			antigravity.Kind: func(ctx context.Context, _ store.Provider, c store.Connection) error { return ag.PollQuota(ctx, c.ID) },
		}})

	mux := http.NewServeMux()
	gw.Register(mux)
	adm.Register(mux)
	ag.Register(mux, adm.Admin)
	mux.HandleFunc("GET /", spa(dist))
	return &App{Handler: gateway.Recoverer(log, mux), Recorder: rec}, nil
}

// EnsureAdmin guarantees an admin can sign in. It returns the generated
// password when it had to create one.
func EnsureAdmin(ctx context.Context, st store.Repository) (user, password string, err error) {
	n, err := st.ActiveAdmins(ctx, 0)
	if err != nil || n > 0 {
		return "", "", err
	}
	id, err := st.SystemUserID(ctx)
	if err != nil {
		return "", "", err
	}
	u, err := st.GetUser(ctx, id)
	if err != nil {
		return "", "", err
	}
	password = auth.RandomToken(15)
	u.PasswordHash, u.Active = auth.HashPassword(password), true
	return u.Username, password, st.SaveUser(ctx, &u)
}

// ResetPassword sets a new random password for a user (CLI recovery).
func ResetPassword(ctx context.Context, st store.Repository, name string) (string, error) {
	u, err := st.UserByName(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		return "", fmt.Errorf("no user %q", name)
	}
	if err != nil {
		return "", err
	}
	pw := auth.RandomToken(15)
	u.PasswordHash, u.Active = auth.HashPassword(pw), true
	if err := st.SaveUser(ctx, &u); err != nil {
		return "", err
	}
	return pw, st.DeleteUserSessions(ctx, u.ID, "")
}

// NewServer applies the connection limits. ReadTimeout covers slow or withheld
// request bodies; net/http lifts it once a body is consumed, so long streaming
// responses are unaffected. There is deliberately no WriteTimeout.
func NewServer(addr string, h http.Handler, readTimeout time.Duration) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: min(10*time.Second, readTimeout),
		ReadTimeout:       readTimeout,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
}
