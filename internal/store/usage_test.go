package store

import (
	"context"
	"testing"
	"time"
)

func TestPruneKeepsDailyTotals(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	old := FmtTime(time.Now().AddDate(0, 0, -30))
	now := FmtTime(time.Now())
	err = s.InsertUsage(ctx, []UsageEvent{
		{Time: old, Model: "m", In: 1, ReqBody: []byte("a")},
		{Time: now, Model: "m", In: 2, ReqBody: []byte("b")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Prune(ctx, time.Now().AddDate(0, 0, -7), time.Now().AddDate(0, 0, -20)); err != nil {
		t.Fatal(err)
	}
	count := func(table string) (n int) {
		s.DB.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n)
		return
	}
	if count("usage_events") != 1 || count("request_details") != 1 || count("usage_daily") != 2 {
		t.Fatal(count("usage_events"), count("request_details"), count("usage_daily"))
	}
}
