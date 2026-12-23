package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dchya24/ai-gateway/internal/app"
	"github.com/dchya24/ai-gateway/internal/config"
	"github.com/dchya24/ai-gateway/internal/obs"
	"github.com/dchya24/ai-gateway/internal/store"
	"github.com/dchya24/ai-gateway/web"
)

var version = "dev" // set with -ldflags "-X main.version=..."

const usageText = `usage: gateway [command]
  serve                  run the gateway (default)
  reset-password <user>  set a new random password
  healthcheck            exit 0 when the local gateway is healthy
  version                print the version`

func main() {
	if err := dispatch(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func dispatch(args []string) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}
	if cmd == "version" {
		fmt.Println(version)
		return nil
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	switch cmd {
	case "serve":
		return serve(cfg)
	case "healthcheck":
		return healthcheck(cfg.Addr)
	case "reset-password":
		if len(args) != 2 {
			return errors.New(usageText)
		}
		ctx := context.Background()
		st, err := store.Open(ctx, cfg.DataDir)
		if err != nil {
			return err
		}
		defer st.Close()
		pw, err := app.ResetPassword(ctx, st, args[1])
		if err == nil {
			fmt.Println("new password:", pw)
		}
		return err
	}
	return errors.New(usageText)
}

func healthcheck(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("unhealthy: %s", resp.Status)
	}
	return nil
}

func serve(cfg *config.Config) error {
	if err := cfg.EnsureSecret(); err != nil {
		return fmt.Errorf("secret: %w", err)
	}
	ring := obs.NewRing(500)
	log := obs.NewLogger(cfg.LogLevel, ring)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DataDir)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()

	user, password, err := app.EnsureAdmin(ctx, st)
	if err != nil {
		return fmt.Errorf("bootstrap admin: %w", err)
	}
	if password != "" {
		// Printed once, outside the logger so it never reaches the log viewer.
		fmt.Fprintf(os.Stderr, "\n  Admin account created. username: %s  password: %s\n  Change it after signing in.\n\n", user, password)
	}

	a, err := app.New(ctx, cfg, st, log, ring, version, web.Dist())
	if err != nil {
		return err
	}
	defer a.Recorder.Close()

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           a.Handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		// No Read/WriteTimeout: streaming responses are long-lived.
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Addr, "version", version, "data_dir", cfg.DataDir)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down", "grace", cfg.ShutdownGrace.String())
		sctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownGrace)
		defer cancel()
		if err := srv.Shutdown(sctx); err != nil {
			return srv.Close() // long-lived streams outlasted the grace period
		}
	}
	return nil
}
