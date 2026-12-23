// Package gemini converts canon to the generateContent format used by
// Antigravity, and its stream back.
package gemini

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"

	"github.com/dchya24/ai-gateway/internal/canon"
	"github.com/dchya24/ai-gateway/internal/format/sse"
)

const maxOutputTokens = 64000

// noSignature is Google's documented placeholder for function calls that were
// not produced by this model turn (e.g. history from another provider).
const noSignature = "skip_thought_signature_validator"

// Signatures remembers thoughtSignature per tool call id, so it can be
// replayed when the client sends the history back. Bounded FIFO.
type Signatures struct {
	mu    sync.Mutex
	m     map[string]string
	order []string
}

const maxSignatures = 2048

func (s *Signatures) Put(id, sig string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]string{}
	}
	if _, ok := s.m[id]; !ok {
		s.order = append(s.order, id)
	}
	s.m[id] = sig
	for len(s.order) > maxSignatures {
		delete(s.m, s.order[0])
		s.order = s.order[1:]
	}
}

func (s *Signatures) Get(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[id]
}

var badName = regexp.MustCompile(`[^a-zA-Z0-9_.:\-]`)

// SanitizeName fits a function name into generateContent's rules.
func SanitizeName(n string) string {
	n = badName.ReplaceAllString(n, "_")
	if n == "" || !(n[0] == '_' || (n[0]|0x20 >= 'a' && n[0]|0x20 <= 'z')) {
		n = "_" + n
	}
	return n[:min(len(n), 64)]
}

// Encode renders the inner "request" object. names maps sanitized tool names
// back to the client's originals.
func Encode(r *canon.Request, sigs *Signatures) (req map[string]any, names map[string]string, err error) {
	names = map[string]string{}
	safe := func(orig string) string {
		n := SanitizeName(orig)
		names[n] = orig
		return n
	}
	req = map[string]any{}
	if len(r.System) > 0 {
		var parts []any
		for _, b := range r.System {
			if b.Type == canon.Text && b.Text != "" {
				parts = append(parts, map[string]any{"text": b.Text})
			}
		}
		if len(parts) > 0 {
			req["systemInstruction"] = map[string]any{"role": "user", "parts": parts}
		}
	}

	toolNames := map[string]string{} // tool_use id -> function name
	contents := []map[string]any{}
	add := func(role string, parts []any) {
		if len(parts) == 0 {
			return
		}
		if n := len(contents); n > 0 && contents[n-1]["role"] == role {
			contents[n-1]["parts"] = append(contents[n-1]["parts"].([]any), parts...)
			return
		}
		contents = append(contents, map[string]any{"role": role, "parts": parts})
	}
	image := func(b canon.Block) (any, error) {
		if b.Data == "" {
			return nil, errors.New("this provider only accepts base64 images, not image URLs")
		}
		return map[string]any{"inlineData": map[string]any{"mimeType": b.MediaType, "data": b.Data}}, nil
	}
	for _, m := range r.Messages {
		role := "user"
		if m.Role == "assistant" {
			role = "model"
		}
		var parts []any
		firstCall := true
		for _, b := range m.Blocks {
			switch b.Type {
			case canon.Text:
				if b.Text != "" {
					parts = append(parts, map[string]any{"text": b.Text})
				}
			case canon.Image:
				p, err := image(b)
				if err != nil {
					return nil, nil, err
				}
				parts = append(parts, p)
			case canon.ToolUse:
				name := safe(b.Name)
				toolNames[b.ID] = name
				var args any
				_ = json.Unmarshal(b.Input, &args)
				if _, ok := args.(map[string]any); !ok {
					args = map[string]any{}
				}
				p := map[string]any{"functionCall": map[string]any{"id": b.ID, "name": name, "args": args}}
				// Only the first call of a parallel group carries a signature.
				if sig := sigs.Get(b.ID); sig != "" {
					p["thoughtSignature"] = sig
				} else if firstCall {
					p["thoughtSignature"] = noSignature
				}
				firstCall = false
				parts = append(parts, p)
			case canon.ToolResult:
				var text []string
				var images []any
				for _, c := range b.Content {
					if c.Type == canon.Text {
						text = append(text, c.Text)
					} else if c.Type == canon.Image {
						p, err := image(c)
						if err != nil {
							return nil, nil, err
						}
						images = append(images, p)
					}
				}
				name := toolNames[b.ToolUseID]
				if name == "" {
					return nil, nil, fmt.Errorf("tool result %q has no matching tool call", b.ToolUseID)
				}
				key := "result"
				if b.IsError {
					key = "error"
				}
				parts = append(parts, map[string]any{"functionResponse": map[string]any{"id": b.ToolUseID, "name": name,
					"response": map[string]any{key: strings.Join(text, "\n")}}})
				parts = append(parts, images...)
			}
			// Prior thinking is not replayed; signatures ride on function calls.
		}
		add(role, parts)
	}
	req["contents"] = contents

	gc := map[string]any{}
	if r.MaxTokens > 0 {
		gc["maxOutputTokens"] = min(r.MaxTokens, maxOutputTokens)
	}
	if r.Temperature != nil {
		gc["temperature"] = *r.Temperature
	}
	if r.TopP != nil {
		gc["topP"] = *r.TopP
	}
	if len(r.Stop) > 0 {
		gc["stopSequences"] = r.Stop
	}
	budget := r.ThinkBudget
	if budget == 0 {
		budget = canon.BudgetFromEffort(r.Effort)
	}
	if budget > 0 {
		gc["thinkingConfig"] = map[string]any{"thinkingBudget": budget, "includeThoughts": true}
		if r.MaxTokens > 0 && r.MaxTokens <= budget {
			gc["maxOutputTokens"] = min(budget+8192, maxOutputTokens)
		}
	}
	req["generationConfig"] = gc

	var decls []any
	seen := map[string]bool{}
	for _, t := range r.Tools {
		n := safe(t.Name)
		if seen[n] {
			continue
		}
		seen[n] = true
		params, err := CleanSchema(t.Schema)
		if err != nil {
			return nil, nil, fmt.Errorf("tool %s: %w", t.Name, err)
		}
		decls = append(decls, map[string]any{"name": n, "description": t.Description, "parameters": params})
	}
	if len(decls) > 0 {
		req["tools"] = []any{map[string]any{"functionDeclarations": decls}}
		cfg := map[string]any{"mode": "VALIDATED"}
		if tc := r.ToolChoice; tc != nil {
			switch tc.Type {
			case "none":
				cfg["mode"] = "NONE"
			case "any":
				cfg["mode"] = "ANY"
			case "tool":
				cfg["mode"], cfg["allowedFunctionNames"] = "ANY", []string{safe(tc.Name)}
			}
		}
		req["toolConfig"] = map[string]any{"functionCallingConfig": cfg}
	}
	return req, names, nil
}

type chunk struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text             string `json:"text"`
				Thought          bool   `json:"thought"`
				ThoughtSignature string `json:"thoughtSignature"`
				FunctionCall     *struct {
					ID   string          `json:"id"`
					Name string          `json:"name"`
					Args json.RawMessage `json:"args"`
				} `json:"functionCall"`
			} `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	Usage *struct {
		Prompt     int `json:"promptTokenCount"`
		Candidates int `json:"candidatesTokenCount"`
		Thoughts   int `json:"thoughtsTokenCount"`
		Cached     int `json:"cachedContentTokenCount"`
	} `json:"usageMetadata"`
	Model string `json:"modelVersion"`
	ID    string `json:"responseId"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func newID() string {
	b := make([]byte, 12)
	rand.Read(b)
	return "call_" + hex.EncodeToString(b)
}

// DecodeStream reads the SSE stream (chunks may be wrapped in "response").
func DecodeStream(rd io.Reader, names map[string]string, sigs *Signatures, emit func(canon.Event) error) error {
	var (
		started  bool
		next     int
		open     = -1
		openType string
		stop     string
		usage    canon.Usage
		sawTool  bool
	)
	closeBlock := func() error {
		if open < 0 {
			return nil
		}
		i := open
		open, openType = -1, ""
		return emit(canon.Event{Type: canon.EvBlockStop, Index: i})
	}
	openBlock := func(b canon.Block) error {
		if err := closeBlock(); err != nil {
			return err
		}
		open, openType = next, b.Type
		next++
		return emit(canon.Event{Type: canon.EvBlockStart, Index: open, Block: b})
	}
	err := sse.Read(rd, func(_, data string) error {
		var w struct {
			chunk
			Response *chunk `json:"response"`
		}
		if json.Unmarshal([]byte(data), &w) != nil {
			return nil
		}
		c := &w.chunk
		if w.Response != nil {
			c = w.Response
		}
		if c.Error != nil {
			return errors.New(c.Error.Message)
		}
		if u := c.Usage; u != nil {
			usage = canon.Usage{Input: u.Prompt - u.Cached, CacheRead: u.Cached, Output: u.Candidates + u.Thoughts, Reasoning: u.Thoughts}
		}
		if !started {
			started = true
			if err := emit(canon.Event{Type: canon.EvStart, ID: c.ID, Model: c.Model, Usage: usage}); err != nil {
				return err
			}
		}
		if len(c.Candidates) == 0 {
			return nil
		}
		cand := c.Candidates[0]
		for _, p := range cand.Content.Parts {
			switch {
			case p.FunctionCall != nil:
				sawTool = true
				id := p.FunctionCall.ID
				if id == "" {
					id = newID()
				}
				if p.ThoughtSignature != "" {
					sigs.Put(id, p.ThoughtSignature)
				}
				name := p.FunctionCall.Name
				if orig := names[name]; orig != "" {
					name = orig
				}
				if err := openBlock(canon.Block{Type: canon.ToolUse, ID: id, Name: name}); err != nil {
					return err
				}
				args := string(p.FunctionCall.Args)
				if args == "" {
					args = "{}"
				}
				if err := emit(canon.Event{Type: canon.EvArgs, Index: open, Text: args}); err != nil {
					return err
				}
				if err := closeBlock(); err != nil {
					return err
				}
			case p.Text != "":
				typ, ev := canon.Text, canon.EvText
				if p.Thought {
					typ, ev = canon.Thinking, canon.EvThinking
				}
				if openType != typ {
					if err := openBlock(canon.Block{Type: typ}); err != nil {
						return err
					}
				}
				if err := emit(canon.Event{Type: ev, Index: open, Text: p.Text}); err != nil {
					return err
				}
			}
		}
		switch cand.FinishReason {
		case "":
		case "MAX_TOKENS":
			stop = canon.StopMax
		case "STOP":
			stop = canon.StopEnd
		case "SAFETY", "RECITATION", "PROHIBITED_CONTENT", "BLOCKLIST":
			stop = canon.StopRefusal
		default:
			return fmt.Errorf("upstream stopped: %s", cand.FinishReason)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !started || stop == "" {
		return io.ErrUnexpectedEOF
	}
	if err := closeBlock(); err != nil {
		return err
	}
	if sawTool && stop == canon.StopEnd {
		stop = canon.StopTool
	}
	return emit(canon.Event{Type: canon.EvStop, StopReason: stop, Usage: usage})
}
