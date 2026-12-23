package router

import (
	"strings"
	"time"
)

// Verdict says how long to sideline an account after a failure.
type Verdict struct {
	Cooldown  time.Duration
	Level     int  // new backoff level
	ModelOnly bool // lock only (connection, model)
}

const (
	backoffBase = 2 * time.Second
	backoffMax  = 5 * time.Minute
	levelMax    = 15
	transient   = 30 * time.Second
	authFailed  = 10 * time.Minute
	retryCap    = 30 * time.Minute
)

type rule struct {
	text     string
	status   int
	cooldown time.Duration
	backoff  bool
}

// Text rules take priority over status rules; order matters.
var rules = []rule{
	{text: "rate limit", backoff: true},
	{text: "too many requests", backoff: true},
	{text: "quota exceeded", backoff: true},
	{text: "capacity", backoff: true},
	{text: "overloaded", backoff: true},
	{text: "no credentials", cooldown: 2 * time.Minute},
	{text: "improperly formed request", cooldown: 2 * time.Minute},
	{text: "request not allowed", cooldown: 5 * time.Second},
	{status: 401, cooldown: authFailed},
	{status: 402, cooldown: authFailed},
	{status: 403, cooldown: authFailed},
	{status: 429, backoff: true},
}

// Classify maps an upstream failure to a verdict. status 0 means the request
// never got a response. Plain client errors do not sideline the account.
func Classify(status int, body string, retryAfter time.Duration, level int) Verdict {
	// Checked before the text rules: these errors echo client input, which must
	// not be able to cool down accounts shared with other users.
	switch status {
	case 400, 404, 413, 415, 422:
		return Verdict{}
	}
	lower := strings.ToLower(body)
	v := Verdict{Cooldown: transient}
	for _, r := range rules {
		if (r.text != "" && strings.Contains(lower, r.text)) || (r.status != 0 && r.status == status) {
			v.Cooldown = r.cooldown
			if r.backoff {
				v.Level = min(level+1, levelMax)
				v.Cooldown = min(backoffBase<<(v.Level-1), backoffMax)
				v.ModelOnly = true
			}
			break
		}
	}
	if retryAfter > 0 {
		v.Cooldown = min(retryAfter, retryCap)
	}
	return v
}
