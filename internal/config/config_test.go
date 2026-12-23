package config

import "testing"

func TestProductionRequiresSecret(t *testing.T) {
	t.Setenv("GATEWAY_ENV", "production")
	t.Setenv("GATEWAY_SECRET", "short")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for short secret in production")
	}
	t.Setenv("GATEWAY_SECRET", "0123456789abcdef0123456789abcdef")
	if _, err := Load(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDefaults(t *testing.T) {
	t.Setenv("GATEWAY_ENV", "")
	t.Setenv("GATEWAY_ADDR", "")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != ":20128" || c.Production {
		t.Fatalf("bad defaults: %+v", c)
	}
}

func TestTrustedProxiesParsing(t *testing.T) {
	t.Setenv("GATEWAY_TRUSTED_PROXIES", " 10.0.0.0/8 , 127.0.0.1 ,")
	c, _ := Load()
	if len(c.TrustedProxies) != 2 {
		t.Fatalf("got %v", c.TrustedProxies)
	}
}
