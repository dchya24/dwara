package gateway

import "testing"

func TestGuard(t *testing.T) {
	g := &guard{maxActive: 1, perMinute: 2}
	release, _, ok := g.enter(1)
	if !ok {
		t.Fatal("first")
	}
	if _, _, ok := g.enter(1); ok {
		t.Fatal("concurrency limit")
	}
	if _, _, ok := g.enter(2); !ok {
		t.Fatal("keys are independent")
	}
	release()
	release, _, ok = g.enter(1)
	if !ok {
		t.Fatal("slot must be freed")
	}
	release()
	if _, retry, ok := g.enter(1); ok || retry <= 0 {
		t.Fatal("rate limit")
	}
}
