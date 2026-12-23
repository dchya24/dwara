package router

import (
	"testing"
	"time"
)

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		after  time.Duration
		level  int
		want   Verdict
	}{
		{429, "", 0, 0, Verdict{Cooldown: 2 * time.Second, Level: 1, ModelOnly: true}},
		{503, "model is Overloaded", 0, 2, Verdict{Cooldown: 8 * time.Second, Level: 3, ModelOnly: true}},
		{429, "", 0, 40, Verdict{Cooldown: backoffMax, Level: levelMax, ModelOnly: true}},
		{429, "", time.Hour, 0, Verdict{Cooldown: retryCap, Level: 1, ModelOnly: true}},
		{401, "", 0, 0, Verdict{Cooldown: authFailed}},
		{500, "request not allowed", 0, 0, Verdict{Cooldown: 5 * time.Second}},
		{500, "boom", 0, 0, Verdict{Cooldown: transient}},
		{400, "bad field", 0, 0, Verdict{}},
		{404, "model no credentials not found: rate limit", time.Hour, 0, Verdict{}},
	} {
		if got := Classify(c.status, c.body, c.after, c.level); got != c.want {
			t.Errorf("%d %q: got %+v want %+v", c.status, c.body, got, c.want)
		}
	}
}
