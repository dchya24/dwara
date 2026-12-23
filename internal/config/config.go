// Package config loads runtime configuration from environment variables.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr           string        // listen address, e.g. ":20128"
	DataDir        string        // directory for the SQLite file
	Secret         string        // GATEWAY_SECRET: encrypts upstream secrets, signs sessions
	Production     bool          // GATEWAY_ENV=production
	TrustedProxies []string      // GATEWAY_TRUSTED_PROXIES: CIDRs/IPs allowed to set X-Forwarded-For
	LogLevel       string        // debug|info|warn|error
	ShutdownGrace  time.Duration // graceful shutdown timeout
	AdminToken     string        // GATEWAY_ADMIN_TOKEN: bootstrap token for the admin API
	AllowLocalUp   bool          // GATEWAY_ALLOW_LOCAL_UPSTREAM=1: allow loopback/private upstream hosts
	MaxBodyBytes   int64         // request body cap
	// Per API key guards; 0 means unlimited.
	KeyMaxConcurrent, KeyRatePerMinute int
	// GATEWAY_ANTIGRAVITY_CLIENT_ID / _CLIENT_SECRET / _USER_AGENT
	AntigravityClientID, AntigravityClientSecret, AntigravityUserAgent string
}

func Load() (*Config, error) {
	if path := os.Getenv("GATEWAY_CONFIG"); path != "" {
		if err := loadFile(path); err != nil {
			return nil, fmt.Errorf("GATEWAY_CONFIG: %w", err)
		}
	}
	c := &Config{
		Addr:                    getenv("GATEWAY_ADDR", ":20128"),
		DataDir:                 getenv("GATEWAY_DATA_DIR", "./data"),
		Secret:                  os.Getenv("GATEWAY_SECRET"),
		Production:              strings.EqualFold(os.Getenv("GATEWAY_ENV"), "production"),
		LogLevel:                getenv("GATEWAY_LOG_LEVEL", "info"),
		ShutdownGrace:           15 * time.Second,
		AdminToken:              os.Getenv("GATEWAY_ADMIN_TOKEN"),
		AllowLocalUp:            os.Getenv("GATEWAY_ALLOW_LOCAL_UPSTREAM") == "1",
		MaxBodyBytes:            32 << 20,
		AntigravityClientID:     os.Getenv("GATEWAY_ANTIGRAVITY_CLIENT_ID"),
		AntigravityClientSecret: os.Getenv("GATEWAY_ANTIGRAVITY_CLIENT_SECRET"),
		AntigravityUserAgent:    os.Getenv("GATEWAY_ANTIGRAVITY_USER_AGENT"),
	}
	if v := os.Getenv("GATEWAY_TRUSTED_PROXIES"); v != "" {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				c.TrustedProxies = append(c.TrustedProxies, p)
			}
		}
	}
	if v := os.Getenv("GATEWAY_SHUTDOWN_GRACE"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("GATEWAY_SHUTDOWN_GRACE must be seconds >= 0, got %q", v)
		}
		c.ShutdownGrace = time.Duration(n) * time.Second
	}
	for name, dst := range map[string]*int{"GATEWAY_KEY_MAX_CONCURRENT": &c.KeyMaxConcurrent, "GATEWAY_KEY_RATE_PER_MINUTE": &c.KeyRatePerMinute} {
		if v := os.Getenv(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("%s must be a number >= 0, got %q", name, v)
			}
			*dst = n
		}
	}
	if c.Production && len(c.Secret) < 32 {
		return nil, fmt.Errorf("GATEWAY_SECRET (>= 32 chars) is required when GATEWAY_ENV=production")
	}
	return c, nil
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// EnsureSecret fills Secret from <DataDir>/secret.key (created on first run)
// when GATEWAY_SECRET is not set. Production requires the env var instead.
func (c *Config) EnsureSecret() error {
	if c.Secret != "" {
		return nil
	}
	if err := os.MkdirAll(c.DataDir, 0o750); err != nil {
		return err
	}
	path := filepath.Join(c.DataDir, "secret.key")
	if b, err := os.ReadFile(path); err == nil && len(b) >= 32 {
		c.Secret = strings.TrimSpace(string(b))
		return nil
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return err
	}
	c.Secret = hex.EncodeToString(buf)
	return os.WriteFile(path, []byte(c.Secret), 0o600)
}

// loadFile applies KEY=VALUE lines as defaults; real environment wins.
func loadFile(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || !strings.HasPrefix(k, "GATEWAY_") {
			return fmt.Errorf("line %d: expected GATEWAY_NAME=value", i+1)
		}
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, strings.Trim(strings.TrimSpace(v), `"'`))
		}
	}
	return nil
}
