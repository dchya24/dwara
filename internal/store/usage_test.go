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

func TestDailyTotalsOutliveEvents(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	old := time.Now().AddDate(0, 0, -200)
	if err := s.InsertUsage(ctx, []UsageEvent{{Time: FmtTime(old), UserID: 7, Model: "m", In: 3, CacheRead: 2, Status: 500, LatencyMS: 40}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Prune(ctx, time.Now(), time.Now().AddDate(0, 0, -90)); err != nil {
		t.Fatal(err)
	}
	f := UsageFilter{UserID: 7, Since: time.Now().AddDate(-1, 0, 0), Daily: true}
	for _, group := range []string{"", "day", "model", "key"} {
		got, err := s.Aggregate(ctx, f, group)
		if err != nil || len(got) != 1 || got[0].Requests != 1 || got[0].Errors != 1 || got[0].In != 5 || got[0].AvgLatency != 40 {
			t.Fatal(group, got, err)
		}
	}
	f.UserID = 8
	if got, _ := s.Aggregate(ctx, f, ""); len(got) != 0 {
		t.Fatal("other users see nothing", got)
	}
}

func TestDeletedUserHistoryIsDetached(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	u := User{Username: "a", PasswordHash: "x", Role: "viewer", Active: true}
	if err := s.SaveUser(ctx, &u); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertUsage(ctx, []UsageEvent{{Time: FmtTime(time.Now()), UserID: u.ID, Model: "m", ReqBody: []byte("secret")}}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	for _, daily := range []bool{false, true} {
		got, err := s.Aggregate(ctx, UsageFilter{UserID: u.ID, Daily: daily}, "")
		if err != nil || len(got) != 0 {
			t.Fatal(daily, got, err)
		}
	}
	var n int
	s.DB.QueryRow(`SELECT count(*) FROM request_details`).Scan(&n)
	if n != 0 {
		t.Fatal("bodies kept")
	}
}
