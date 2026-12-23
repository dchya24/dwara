// Package config loads runtime configuration from environment variables.
package config

import (
	"fmt"
	"os"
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
}

func Load() (*Config, error) {
	c := &Config{
		Addr:          getenv("GATEWAY_ADDR", ":20128"),
		DataDir:       getenv("GATEWAY_DATA_DIR", "./data"),
		Secret:        os.Getenv("GATEWAY_SECRET"),
		Production:    strings.EqualFold(os.Getenv("GATEWAY_ENV"), "production"),
		LogLevel:      getenv("GATEWAY_LOG_LEVEL", "info"),
		ShutdownGrace: 15 * time.Second,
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
