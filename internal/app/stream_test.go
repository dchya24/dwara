package app

import (
	"bufio"
	"encoding/json"
	"strings"
	"testing"

	"github.com/dchya24/ai-gateway/internal/format/sse"
)

const start = `{"id":"c1","model":"m","choices":[{"index":0,"delta":{"content":"par"}}]}`

// Upstream streams keyed by model name, all in Chat Completions format.
var scripted = map[string][]string{
	"truncated": {start},
	"miderror":  {start, `{"error":{"message":"upstream exploded"}}`},
	"parallel": {
		`{"id":"c1","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"f","arguments":"{\"n\":"}}]}}]}`,
		`{"id":"c1","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"1}"}},{"index":1,"id":"b","type":"function","function":{"name":"g","arguments":"{\"n\":2}"}}]}}]}`,
		`{"id":"c1","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`, `[DONE]`,
	},
	"custom": {
		`{"id":"c1","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"p","type":"function","function":{"name":"apply_patch","arguments":"{\"input\":\"*** Begin"}}]}}]}`,
		`{"id":"c1","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":" Patch\"}"}}]}}]}`,
		`{"id":"c1","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`, `[DONE]`,
	},
}

var paths = []string{"/v1/chat/completions", "/v1/messages", "/v1/responses"}

// A broken upstream stream must end in an explicit error, never a normal stop.
func TestBrokenStreams(t *testing.T) {
	for _, model := range []string{"oa/truncated", "oa/miderror"} {
		for _, path := range paths {
			e := newEnv(t)
			code, out := e.call(path, requests(model, true)[path])
			if code != 200 || !strings.Contains(out, "par") || !strings.Contains(out, "error") {
				t.Errorf("%s %s: %d %s", model, path, code, out)
			}
			for _, done := range []string{"[DONE]", "message_stop", "response.completed", `"finish_reason":"stop"`} {
				if strings.Contains(out, done) {
					t.Errorf("%s %s: looks successful (%s): %s", model, path, done, out)
				}
			}
		}
	}
}

func events(t *testing.T, out string) (list []map[string]any) {
	t.Helper()
	sse.Read(bufio.NewReader(strings.NewReader(out)), func(_, data string) error {
		var v map[string]any
		if json.Unmarshal([]byte(data), &v) == nil {
			list = append(list, v)
		}
		return nil
	})
	return
}

func TestParallelToolCalls(t *testing.T) {
	e := newEnv(t)
	_, out := e.call("/v1/messages", requests("oa/parallel", true)["/v1/messages"])
	// Each call is its own block: started, filled and stopped before the next.
	var seq []string
	for _, ev := range events(t, out) {
		typ, _ := ev["type"].(string)
		if strings.HasPrefix(typ, "content_block") {
			b, _ := json.Marshal(ev["index"])
			seq = append(seq, strings.TrimPrefix(typ, "content_block_")+string(b))
		}
	}
	if got := strings.Join(seq, " "); got != "start0 delta0 delta0 stop0 start1 delta1 stop1" {
		t.Fatal(got, out)
	}
}

func TestCodexCustomTool(t *testing.T) {
	e := newEnv(t)
	body := `{"model":"oa/custom","stream":true,"input":"fix","tools":[{"type":"custom","name":"apply_patch"}]}`
	code, out := e.call("/v1/responses", body)
	if code != 200 {
		t.Fatal(code, out)
	}
	var got []string
	seq := -1.0
	for _, ev := range events(t, out) {
		typ := ev["type"].(string)
		if n := ev["sequence_number"].(float64); n != seq+1 {
			t.Fatal("sequence_number gap at", typ)
		} else {
			seq = n
		}
		if typ == "response.function_call_arguments.delta" {
			t.Fatal("custom tool must not stream JSON arguments")
		}
		if typ == "response.output_item.done" {
			item := ev["item"].(map[string]any)
			got = append(got, item["type"].(string), item["call_id"].(string), item["input"].(string))
		}
	}
	if strings.Join(got, "|") != "custom_tool_call|p|*** Begin Patch" {
		t.Fatal(got, out)
	}
}
