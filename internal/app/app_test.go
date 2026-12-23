package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/dchya24/dwara/internal/config"
	"github.com/dchya24/dwara/internal/obs"
	"github.com/dchya24/dwara/internal/store"
)

const adminToken = "test-admin-token-0123456789"

// ---- fake upstreams: always answer with reasoning, text and one tool call ----

func fakeOpenAI(seen *atomic.Value) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen.Store(string(b))
		var in map[string]any
		json.Unmarshal(b, &in)
		switch {
		case strings.HasSuffix(r.URL.Path, "/models"):
			io.WriteString(w, `{"data":[{"id":"m1"},{"id":"m2"}]}`)
		case strings.HasSuffix(r.URL.Path, "/embeddings"):
			io.WriteString(w, `{"data":[{"embedding":[0.1]}],"usage":{"prompt_tokens":3,"total_tokens":3}}`)
		case in["model"] == "limited":
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(429)
			io.WriteString(w, `{"error":{"message":"rate limit reached"}}`)
		case in["model"] == "broken":
			w.WriteHeader(500)
			io.WriteString(w, `{"error":{"message":"boom"}}`)
		case scripted[fmt.Sprint(in["model"])] != nil:
			w.Header().Set("Content-Type", "text/event-stream")
			for _, c := range scripted[fmt.Sprint(in["model"])] {
				io.WriteString(w, "data: "+c+"\n\n")
			}
		case in["stream"] == true:
			w.Header().Set("Content-Type", "text/event-stream")
			for _, c := range []string{
				`{"id":"c1","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"hmm"}}]}`,
				`{"id":"c1","model":"m1","choices":[{"index":0,"delta":{"content":"Hello"}}]}`,
				`{"id":"c1","model":"m1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"get_weather","arguments":""}}]}}]}`,
				`{"id":"c1","model":"m1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"city\":"}}]}}]}`,
				`{"id":"c1","model":"m1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"Bogor\"}"}}]}}]}`,
				`{"id":"c1","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
				`{"id":"c1","model":"m1","choices":[],"usage":{"prompt_tokens":11,"completion_tokens":7,"prompt_tokens_details":{"cached_tokens":1}}}`,
				`[DONE]`,
			} {
				io.WriteString(w, "data: "+c+"\n\n")
			}
		default:
			io.WriteString(w, `{"id":"c1","model":"m1","choices":[{"message":{"role":"assistant","content":"Hello","reasoning_content":"hmm","tool_calls":[{"id":"call_1","type":"function","function":{"name":"get_weather","arguments":"{\"city\":\"Bogor\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":11,"completion_tokens":7}}`)
		}
	}
}

func fakeAnthropic(seen *atomic.Value) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen.Store(string(b))
		if r.Header.Get("x-api-key") != "sk-up" {
			w.WriteHeader(401)
			return
		}
		var in map[string]any
		json.Unmarshal(b, &in)
		if strings.HasSuffix(r.URL.Path, "/count_tokens") {
			io.WriteString(w, `{"input_tokens":42}`)
			return
		}
		if in["stream"] != true {
			io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude","content":[{"type":"thinking","thinking":"hmm","signature":"sig"},{"type":"text","text":"Hello"},{"type":"tool_use","id":"toolu_1","name":"get_weather","input":{"city":"Bogor"}}],"stop_reason":"tool_use","usage":{"input_tokens":10,"output_tokens":7}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range []string{
			`{"type":"message_start","message":{"id":"msg_1","model":"claude","usage":{"input_tokens":10,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"hmm"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Hello"}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_1","name":"get_weather","input":{}}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"city\":\"Bogor\"}"}}`,
			`{"type":"content_block_stop","index":2}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}`,
			`{"type":"message_stop"}`,
		} {
			var t struct{ Type string }
			json.Unmarshal([]byte(e), &t)
			io.WriteString(w, "event: "+t.Type+"\ndata: "+e+"\n\n")
		}
	}
}

// ---- harness ----

type env struct {
	t    *testing.T
	url  string
	app  *App
	st   *store.Store
	key  string
	seen *atomic.Value
}

func (e *env) do(method, path, body string, hdr map[string]string) (int, string) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.url+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func (e *env) admin(method, path, body string) string {
	e.t.Helper()
	code, out := e.do(method, path, body, map[string]string{"Authorization": "Bearer " + adminToken})
	if code >= 300 {
		e.t.Fatalf("%s %s: %d %s", method, path, code, out)
	}
	return out
}

func (e *env) call(path, body string) (int, string) {
	e.t.Helper()
	return e.do("POST", path, body, map[string]string{"Authorization": "Bearer " + e.key})
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	seen := &atomic.Value{}
	oa := httptest.NewServer(fakeOpenAI(seen))
	an := httptest.NewServer(fakeAnthropic(seen))
	cfg := &config.Config{Secret: "test-secret", AdminToken: adminToken, AllowLocalUp: true, MaxBodyBytes: 1 << 20}
	a, err := New(ctx, cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)), obs.NewRing(10), "test",
		fstest.MapFS{"index.html": {Data: []byte("<html>dash</html>")}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler)
	t.Cleanup(func() { srv.Close(); oa.Close(); an.Close(); a.Recorder.Close(); st.Close() })
	e := &env{t: t, url: srv.URL, app: a, st: st, seen: seen}
	e.admin("POST", "/api/providers", `{"kind":"openai","name":"OA","prefix":"oa","base_url":"`+oa.URL+`/v1"}`)
	e.admin("POST", "/api/providers", `{"kind":"anthropic","name":"AN","prefix":"an","base_url":"`+an.URL+`"}`)
	e.admin("POST", "/api/connections", `{"provider_id":1,"name":"a","api_key":"sk-up"}`)
	e.admin("POST", "/api/connections", `{"provider_id":2,"name":"b","api_key":"sk-up"}`)
	var k struct{ Key string }
	json.Unmarshal([]byte(e.admin("POST", "/api/keys", `{"name":"test"}`)), &k)
	e.key = k.Key
	return e
}

const tool = `{"type":"object","properties":{"city":{"type":"string"}}}`

func requests(model string, stream bool) map[string]string {
	s := "false"
	if stream {
		s = "true"
	}
	return map[string]string{
		"/v1/chat/completions": `{"model":"` + model + `","stream":` + s + `,"stream_options":{"include_usage":true},"messages":[{"role":"system","content":"be brief"},{"role":"user","content":"weather?"}],"tools":[{"type":"function","function":{"name":"get_weather","parameters":` + tool + `}}]}`,
		"/v1/messages":         `{"model":"` + model + `","stream":` + s + `,"max_tokens":100,"system":"be brief","messages":[{"role":"user","content":[{"type":"text","text":"weather?"}]}],"tools":[{"name":"get_weather","input_schema":` + tool + `}]}`,
		"/v1/responses":        `{"model":"` + model + `","stream":` + s + `,"instructions":"be brief","input":"weather?","tools":[{"type":"function","name":"get_weather","parameters":` + tool + `}]}`,
	}
}

// Every client format × upstream kind × stream mode keeps text and tool call.
func TestFormatMatrix(t *testing.T) {
	e := newEnv(t)
	done := map[string]string{"/v1/chat/completions": "[DONE]", "/v1/messages": "message_stop", "/v1/responses": "response.completed"}
	for _, model := range []string{"oa/m1", "an/claude"} {
		for _, stream := range []bool{false, true} {
			for path, body := range requests(model, stream) {
				code, out := e.call(path, body)
				name := path + " " + model
				if code != 200 {
					t.Fatalf("%s: %d %s", name, code, out)
				}
				for _, want := range []string{"Hello", "get_weather", "Bogor", "hmm"} {
					if !strings.Contains(out, want) {
						t.Errorf("%s stream=%v: missing %q in %s", name, stream, want, out)
					}
				}
				if stream && !strings.Contains(out, done[path]) {
					t.Errorf("%s: stream not terminated: %s", name, out)
				}
				if !stream && !json.Valid([]byte(out)) {
					t.Errorf("%s: invalid JSON %s", name, out)
				}
				if got := e.seen.Load().(string); !strings.Contains(got, "be brief") || !strings.Contains(got, "get_weather") {
					t.Errorf("%s: upstream request lost fields: %s", name, got)
				}
			}
		}
	}
}

func TestToolResultRoundTrip(t *testing.T) {
	e := newEnv(t)
	code, out := e.call("/v1/chat/completions", `{"model":"an/claude","messages":[{"role":"user","content":"w?"},{"role":"assistant","content":null,"tool_calls":[{"id":"call:1","type":"function","function":{"name":"f","arguments":"{}"}}]},{"role":"tool","tool_call_id":"call:1","content":"sunny"}]}`)
	got := e.seen.Load().(string)
	if code != 200 || !strings.Contains(got, `"tool_use_id":"call_1"`) || !strings.Contains(got, `"id":"call_1"`) {
		t.Fatalf("%d %s\nupstream: %s", code, out, got)
	}
}

func TestResponsesStatefulRejected(t *testing.T) {
	e := newEnv(t)
	if code, out := e.call("/v1/responses", `{"model":"oa/m1","input":"x","previous_response_id":"r"}`); code != 400 || !strings.Contains(out, "stateless") {
		t.Fatal(code, out)
	}
}

func TestPassthroughKeepsUnknownFields(t *testing.T) {
	e := newEnv(t)
	_, out := e.call("/v1/chat/completions", `{"model":"oa/m1","stream":true,"vendor_x":{"a":1},"messages":[]}`)
	got := e.seen.Load().(string)
	if !strings.Contains(got, `"vendor_x":{"a":1}`) || !strings.Contains(got, `"model":"m1"`) {
		t.Fatal(got)
	}
	// Usage was requested upstream for accounting but not by the client.
	if strings.Contains(out, `"choices":[]`) || !strings.Contains(out, "[DONE]") {
		t.Fatal(out)
	}
}

func TestComboFallbackAndCooldown(t *testing.T) {
	e := newEnv(t)
	e.admin("POST", "/api/combos", `{"name":"mix","strategy":"fallback","models":["oa/limited","oa/broken","an/claude"]}`)
	e.admin("POST", "/api/aliases", `{"alias":"smart","target":"mix"}`)
	for range 2 {
		code, out := e.call("/v1/chat/completions", `{"model":"smart","messages":[{"role":"user","content":"hi"}]}`)
		if code != 200 || !strings.Contains(out, "Hello") {
			t.Fatal(code, out)
		}
	}
	// The broken target cooled the whole account; only the lock remains model-scoped.
	cs, _ := e.st.ListConnections(context.Background(), 1)
	if cs[0].CooldownUntil.IsZero() {
		t.Fatal("expected cooldown after 500")
	}
	code, out := e.call("/v1/chat/completions", `{"model":"oa/m1","messages":[]}`)
	if code != 429 {
		t.Fatal("cooling account should report 429", code, out)
	}
}

func TestAuthAndModelPolicy(t *testing.T) {
	e := newEnv(t)
	if code, _ := e.do("POST", "/v1/chat/completions", `{}`, nil); code != 401 {
		t.Fatal(code)
	}
	if code, _ := e.do("POST", "/v1/chat/completions?key="+e.key, `{}`, nil); code != 401 {
		t.Fatal("query keys must be rejected", code)
	}
	var k struct{ Key string }
	json.Unmarshal([]byte(e.admin("POST", "/api/keys", `{"name":"limited","models":["an/*"]}`)), &k)
	e.key = k.Key
	if code, out := e.call("/v1/chat/completions", `{"model":"oa/m1","messages":[]}`); code != 403 {
		t.Fatal(code, out)
	}
	if code, out := e.call("/v1/messages/count_tokens", `{"model":"an/claude","messages":[]}`); code != 200 || !strings.Contains(out, "42") {
		t.Fatal(code, out)
	}
}

func TestEmbeddingsModelsAndUsage(t *testing.T) {
	e := newEnv(t)
	e.admin("POST", "/api/providers/1/sync-models", ``)
	e.admin("POST", "/api/pricing", `{"model":"m1","in_per_mtok_micros":1000000,"out_per_mtok_micros":2000000}`)
	if code, out := e.call("/v1/embeddings", `{"model":"oa/m1","input":"x"}`); code != 200 {
		t.Fatal(code, out)
	}
	if _, out := e.do("GET", "/v1/models", "", map[string]string{"x-api-key": e.key}); !strings.Contains(out, "oa/m2") {
		t.Fatal(out)
	}
	e.call("/v1/chat/completions", `{"model":"oa/m1","messages":[]}`)
	e.app.Recorder.Close()
	sum := e.admin("GET", "/api/usage/summary", "")
	// 3 (embedding) + 11 input tokens at 1/token, 7 output at 2/token.
	if !strings.Contains(sum, `"requests":2`) || !strings.Contains(sum, `"cost_micros":28`) {
		t.Fatal(sum)
	}
}

func TestBulkModelsAndUpstream(t *testing.T) {
	e := newEnv(t)
	up := e.admin("GET", "/api/providers/1/upstream-models", "")
	if !strings.Contains(up, `"m1"`) || !strings.Contains(up, `"m2"`) {
		t.Fatal("upstream models:", up)
	}
	added := e.admin("POST", "/api/models/bulk", `{"provider_id":1,"model_ids":["m1","m2","m1"," "]}`)
	if !strings.Contains(added, `"added":2`) {
		t.Fatal("bulk add:", added)
	}
	var ms []struct {
		ID      int64  `json:"id"`
		ModelID string `json:"model_id"`
	}
	json.Unmarshal([]byte(e.admin("GET", "/api/models", "")), &ms)
	if len(ms) != 2 {
		t.Fatalf("expected 2 models, got %v", ms)
	}
	del := e.admin("POST", "/api/models/bulk-delete", fmt.Sprintf(`{"ids":[%d,%d]}`, ms[0].ID, ms[1].ID))
	if !strings.Contains(del, `"deleted":2`) {
		t.Fatal("bulk delete:", del)
	}
	if out := e.admin("GET", "/api/models", ""); strings.TrimSpace(out) != "[]" {
		t.Fatal("expected empty models after bulk delete:", out)
	}
}

func TestSessionsRolesAndCSRF(t *testing.T) {
	e := newEnv(t)
	e.admin("POST", "/api/users", `{"username":"vee","password":"viewer-password","role":"viewer","model_ceiling":["an/*"]}`)
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	send := func(method, path, body, csrf string) (int, string) {
		req, _ := http.NewRequest(method, e.url+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	code, out := send("POST", "/api/auth/login", `{"username":"vee","password":"viewer-password"}`, "")
	var login struct {
		CSRF string `json:"csrf_token"`
	}
	json.Unmarshal([]byte(out), &login)
	if code != 200 || login.CSRF == "" || strings.Contains(out, "argon2") {
		t.Fatal(code, out)
	}
	if code, _ := send("GET", "/api/providers", "", ""); code != 403 {
		t.Fatal("viewer must not list providers", code)
	}
	if code, _ := send("POST", "/api/keys", `{"name":"k"}`, ""); code != 403 {
		t.Fatal("missing CSRF must fail", code)
	}
	if code, _ := send("POST", "/api/keys", `{"name":"k","models":["oa/m1"]}`, login.CSRF); code != 400 {
		t.Fatal("ceiling must apply", code)
	}
	code, out = send("POST", "/api/keys", `{"name":"k"}`, login.CSRF)
	var k struct{ Key string }
	json.Unmarshal([]byte(out), &k)
	if code != 200 {
		t.Fatal(code, out)
	}
	e.key = k.Key
	if code, _ := e.call("/v1/chat/completions", `{"model":"oa/m1","messages":[]}`); code != 403 {
		t.Fatal("ceiling must apply at request time", code)
	}
	for range 5 {
		send("POST", "/api/auth/login", `{"username":"vee","password":"nope"}`, "")
	}
	if code, _ := send("POST", "/api/auth/login", `{"username":"vee","password":"viewer-password"}`, ""); code != 429 {
		t.Fatal("limiter", code)
	}
}

func TestSPAAndHealth(t *testing.T) {
	e := newEnv(t)
	if code, out := e.do("GET", "/providers", "", nil); code != 200 || !strings.Contains(out, "dash") {
		t.Fatal(code, out)
	}
	if code, _ := e.do("GET", "/api/nope", "", nil); code != 404 {
		t.Fatal(code)
	}
	if code, _ := e.do("GET", "/healthz", "", nil); code != 200 {
		t.Fatal(code)
	}
}

func TestEnsureAdmin(t *testing.T) {
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_, pw, err := EnsureAdmin(context.Background(), st)
	if err != nil || pw == "" {
		t.Fatal(pw, err)
	}
	if _, pw2, _ := EnsureAdmin(context.Background(), st); pw2 != "" {
		t.Fatal("must only bootstrap once")
	}
}
