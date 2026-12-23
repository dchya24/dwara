package auth

import (
	"fmt"
	"testing"
	"time"
)

func TestLimiterSurvivesFlood(t *testing.T) {
	l := &Limiter{Max: 5, Window: time.Hour}
	for range 4 {
		l.Allow("ip:a", "user:victim")
	}
	// A blocked address cannot create buckets for new usernames.
	for i := range 3 * maxSubjects {
		l.Allow("ip:b", fmt.Sprint("user:junk", i))
	}
	if len(l.m) > 10 {
		t.Fatal("buckets", len(l.m))
	}
	// Even many addresses cannot push out a bucket that has real history.
	for i := range 3 * maxSubjects {
		l.Allow(fmt.Sprint("ip:", i))
	}
	if len(l.m) > maxSubjects {
		t.Fatal("unbounded", len(l.m))
	}
	if !l.Allow("ip:c", "user:victim") || l.Allow("ip:d", "user:victim") {
		t.Fatal("victim's failure count was lost")
	}
}
