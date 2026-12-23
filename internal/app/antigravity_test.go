package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/dchya24/ai-gateway/internal/provider/antigravity"
)

type fakeGoogle struct {
	mu       sync.Mutex
	requests []string
	tokens   []string // Authorization of each generation call
	issued   int
}

func (f *fakeGoogle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/token":
		f.issued++
		json.NewEncoder(w).Encode(map[string]any{"access_token": "at" + strings.Repeat("x", f.issued), "refresh_token": "rt", "expires_in": 3600})
	case r.URL.Path == "/userinfo":
		io.WriteString(w, `{"email":"a@example.com"}`)
	case strings.HasSuffix(r.URL.Path, ":loadCodeAssist"):
		io.WriteString(w, `{"cloudaicompanionProject":"proj-1"}`)
	case strings.HasSuffix(r.URL.Path, ":fetchAvailableModels"):
		io.WriteString(w, `{"models":{"gem":{"quotaInfo":{"remainingFraction":0.5,"resetTime":"2099-01-01T00:00:00Z"}}}}`)
	default:
		f.requests = append(f.requests, string(b))
		f.tokens = append(f.tokens, r.Header.Get("Authorization"))
		if r.Header.Get("Authorization") == "Bearer atx" && strings.Contains(string(b), "expire-me") {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"response":{"responseId":"r1","candidates":[{"content":{"parts":[{"text":"hmm","thought":true},{"text":"Hello"},{"functionCall":{"id":"fc1","name":"get_weather","args":{"city":"Bogor"}},"thoughtSignature":"SIG123"}]}}]}}`+"\n\n")
		io.WriteString(w, `data: {"response":{"candidates":[{"content":{"parts":[]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":9,"candidatesTokenCount":4,"thoughtsTokenCount":1}}}`+"\n\n")
	}
}

func TestAntigravity(t *testing.T) {
	g := &fakeGoogle{}
	up := httptest.NewServer(g)
	defer up.Close()
	override = func(c *antigravity.Config) {
		c.ClientID, c.ClientSecret = "id", "secret"
		c.TokenURL, c.UserInfoURL, c.APIBase, c.ProjectBase = up.URL+"/token", up.URL+"/userinfo", up.URL, up.URL
	}
	defer func() { override = nil }()
	e := newEnv(t)
	e.admin("POST", "/api/providers", `{"kind":"antigravity","name":"AG","prefix":"ag"}`)

	var start struct{ URL, State string }
	json.Unmarshal([]byte(e.admin("GET", "/api/oauth/antigravity/start", "")), &start)
	redirect := "http://localhost:51121/oauth-callback?code=c&state=" + url.QueryEscape(start.State)
	conn := e.admin("POST", "/api/oauth/antigravity/exchange", `{"provider_id":3,"redirect_url":"`+redirect+`"}`)
	if !strings.Contains(conn, "a@example.com") || strings.Contains(conn, "atx") {
		t.Fatal(conn)
	}
	// A state can only be used once.
	code, _ := e.do("POST", "/api/oauth/antigravity/exchange", `{"provider_id":3,"redirect_url":"`+redirect+`"}`,
		map[string]string{"Authorization": "Bearer " + adminToken})
	if code != 400 {
		t.Fatal("state reuse", code)
	}

	for _, stream := range []bool{false, true} {
		for path, body := range requests("ag/gem", stream) {
			code, out := e.call(path, body)
			if code != 200 {
				t.Fatal(path, code, out)
			}
			for _, want := range []string{"Hello", "get_weather", "Bogor", "hmm"} {
				if !strings.Contains(out, want) {
					t.Errorf("%s stream=%v: missing %q in %s", path, stream, want, out)
				}
			}
		}
	}

	// The signature comes back with the client's history.
	code, out := e.call("/v1/chat/completions", `{"model":"ag/gem","messages":[{"role":"user","content":"expire-me"},{"role":"assistant","tool_calls":[{"id":"fc1","type":"function","function":{"name":"get_weather","arguments":"{}"}}]},{"role":"tool","tool_call_id":"fc1","content":"sunny"}]}`)
	g.mu.Lock()
	last, tok := g.requests[len(g.requests)-1], g.tokens[len(g.tokens)-1]
	g.mu.Unlock()
	if code != 200 || !strings.Contains(last, "SIG123") || !strings.Contains(last, `"project":"proj-1"`) {
		t.Fatal(code, out, last)
	}
	if tok == "Bearer atx" {
		t.Fatal("401 must force a token refresh")
	}

	e.admin("POST", "/api/quota/refresh", ``)
	if q := e.admin("GET", "/api/quota", ""); !strings.Contains(q, `"remaining_fraction":0.5`) {
		t.Fatal(q)
	}
}
