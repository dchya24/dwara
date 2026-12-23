package app

import (
	"context"
	"testing"

	"github.com/dchya24/ai-gateway/internal/router"
)

func TestStickyRoundRobin(t *testing.T) {
	e := newEnv(t)
	e.admin("POST", "/api/combos", `{"name":"rr","strategy":"round-robin","sticky_limit":2,"models":["oa/a","oa/b"]}`)
	r := router.New(e.st)
	got := ""
	for range 6 {
		ts, err := r.Resolve(context.Background(), "rr")
		if err != nil || len(ts) != 2 {
			t.Fatal(ts, err)
		}
		got += ts[0].Model
	}
	if got != "aabbaa" {
		t.Fatal(got)
	}
}
