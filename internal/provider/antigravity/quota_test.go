package antigravity

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/dchya24/ai-gateway/internal/store"
)

func TestOrderRotatesAndSkipsExhausted(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := store.Provider{Kind: Kind, Name: "ag", Prefix: "ag", Active: true}
	if err := st.SaveProvider(ctx, &p); err != nil {
		t.Fatal(err)
	}
	var conns []store.Connection
	for _, n := range []string{"a", "b", "c"} {
		c := store.Connection{ProviderID: p.ID, Name: n, AuthType: "oauth", Priority: 100, Active: true}
		if err := st.SaveConnection(ctx, &c); err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
	}
	s := New(Config{}, st, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	first := map[string]int{}
	for range 6 {
		first[s.Order(ctx, p.ID, "m", conns)[0].Name]++
	}
	if first["a"] != 2 || first["b"] != 2 || first["c"] != 2 {
		t.Fatal("not round-robin", first)
	}
	if err := st.ReplaceQuota(ctx, conns[0].ID, []store.Quota{{Group: "m", Remaining: 0, ResetAt: time.Now().Add(time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		if got := s.Order(ctx, p.ID, "m", conns); got[2].Name != "a" {
			t.Fatal("exhausted account must be last", got[0].Name, got[1].Name, got[2].Name)
		}
	}
}
