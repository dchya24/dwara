// Package app wires every component into one HTTP handler.
package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/dchya24/ai-gateway/internal/admin"
	"github.com/dchya24/ai-gateway/internal/auth"
	"github.com/dchya24/ai-gateway/internal/config"
	"github.com/dchya24/ai-gateway/internal/crypt"
	"github.com/dchya24/ai-gateway/internal/gateway"
	"github.com/dchya24/ai-gateway/internal/obs"
	"github.com/dchya24/ai-gateway/internal/provider"
	"github.com/dchya24/ai-gateway/internal/router"
	"github.com/dchya24/ai-gateway/internal/store"
	"github.com/dchya24/ai-gateway/internal/usage"
)

type App struct {
	Handler  http.Handler
	Recorder *usage.Recorder
}

// New builds the application. Background jobs stop when ctx ends.
func New(ctx context.Context, cfg *config.Config, st *store.Store, log *slog.Logger, ring *obs.Ring, version string, dist fs.FS) (*App, error) {
	box, err := crypt.New(cfg.Secret)
	if err != nil {
		return nil, err
	}
	proxies, err := auth.ParseProxies(cfg.TrustedProxies)
	if err != nil {
		return nil, fmt.Errorf("GATEWAY_TRUSTED_PROXIES: %w", err)
	}
	client := provider.NewClient(cfg.AllowLocalUp)
	rec := usage.New(st, log)
	go rec.RunRetention(ctx)

	gw := gateway.New(gateway.Options{Log: log, Version: version, Store: st, Router: router.New(st), Box: box,
		Client: client, MaxBody: cfg.MaxBodyBytes, Record: rec.Record})
	adm := admin.New(admin.Options{Log: log, Store: st, Box: box, Client: client, Ring: ring, Proxies: proxies,
		AdminToken: cfg.AdminToken, AllowLocalUp: cfg.AllowLocalUp})

	mux := http.NewServeMux()
	gw.Register(mux)
	adm.Register(mux)
	mux.HandleFunc("GET /", spa(dist))
	return &App{Handler: gateway.Recoverer(log, mux), Recorder: rec}, nil
}

// EnsureAdmin guarantees an admin can sign in. It returns the generated
// password when it had to create one.
func EnsureAdmin(ctx context.Context, st *store.Store) (user, password string, err error) {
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
func ResetPassword(ctx context.Context, st *store.Store, name string) (string, error) {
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
