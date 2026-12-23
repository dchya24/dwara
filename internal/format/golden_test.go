package format_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/dchya24/ai-gateway/internal/canon"
	"github.com/dchya24/ai-gateway/internal/format/anthropic"
	"github.com/dchya24/ai-gateway/internal/format/gemini"
	"github.com/dchya24/ai-gateway/internal/format/openai"
	"github.com/dchya24/ai-gateway/internal/format/responses"
)

var update = flag.Bool("update", false, "rewrite golden files")

var decoders = map[string]func([]byte) (*canon.Request, error){
	"openai": openai.DecodeRequest, "anthropic": anthropic.DecodeRequest, "responses": responses.DecodeRequest,
}

var encoders = map[string]func(*canon.Request) ([]byte, error){
	"openai": openai.EncodeRequest, "anthropic": anthropic.EncodeRequest,
	"gemini": func(r *canon.Request) ([]byte, error) {
		// Gemini cannot fetch image URLs; drop them for the golden file.
		c := *r
		c.Messages = nil
		for _, m := range r.Messages {
			var bs []canon.Block
			for _, b := range m.Blocks {
				if b.Type != canon.Image || b.Data != "" {
					bs = append(bs, b)
				}
			}
			c.Messages = append(c.Messages, canon.Message{Role: m.Role, Blocks: bs})
		}
		req, _, err := gemini.Encode(&c, &gemini.Signatures{})
		if err != nil {
			return nil, err
		}
		return json.Marshal(req)
	},
}

func load(t *testing.T, name string) *canon.Request {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".req.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := decoders[name](b)
	if err != nil {
		t.Fatal(name, err)
	}
	return r
}

// Every client format encoded for every upstream matches its reviewed output.
func TestGoldenRequests(t *testing.T) {
	for from := range decoders {
		for to, enc := range encoders {
			out, err := enc(load(t, from))
			if err != nil {
				t.Fatal(from, to, err)
			}
			var buf bytes.Buffer
			if err := json.Indent(&buf, out, "", " "); err != nil {
				t.Fatal(err)
			}
			path := "testdata/" + from + "_to_" + to + ".golden.json"
			if *update {
				os.WriteFile(path, append(buf.Bytes(), '\n'), 0o644)
				continue
			}
			want, _ := os.ReadFile(path)
			if string(bytes.TrimSpace(want)) != buf.String() {
				t.Errorf("%s differs (go test ./internal/format -update to accept):\n%s", path, buf.String())
			}
		}
	}
}

// normalize compares JSON payloads by value, not by spelling.
func normalize(r *canon.Request) any {
	// Chat Completions carries the system prompt as one message.
	c := *r
	var sys []string
	for _, b := range r.System {
		sys = append(sys, b.Text)
	}
	c.System = []canon.Block{{Type: canon.Text, Text: strings.Join(sys, "\n")}}
	b, _ := json.Marshal(&c)
	var v any
	json.Unmarshal(b, &v)
	return v
}

// Encoding to the same format and decoding again loses nothing.
func TestRoundTrip(t *testing.T) {
	for _, name := range []string{"openai", "anthropic"} {
		first := load(t, name)
		b, err := encoders[name](first)
		if err != nil {
			t.Fatal(err)
		}
		second, err := decoders[name](b)
		if err != nil {
			t.Fatal(err, string(b))
		}
		if x, y := normalize(first), normalize(second); !reflect.DeepEqual(x, y) {
			a, _ := json.Marshal(x)
			c, _ := json.Marshal(y)
			t.Errorf("%s round trip:\n first %s\nsecond %s", name, a, c)
		}
	}
}

func TestNestedToolResultRejected(t *testing.T) {
	body := `{"model":"m","messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":[{"type":"tool_result","tool_use_id":"b","content":"x"}]}]}]}`
	if _, err := anthropic.DecodeRequest([]byte(body)); err == nil {
		t.Fatal("nested tool_result must be rejected")
	}
}
