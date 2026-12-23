package openai

import (
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/dchya24/ai-gateway/internal/canon"
	"github.com/dchya24/ai-gateway/internal/format/sse"
)

type wireUsage struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	TotalTokens         int `json:"total_tokens"`
	PromptTokensDetails *struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details,omitempty"`
	CompletionTokensDetails *struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details,omitempty"`
}

func (u *wireUsage) canon() canon.Usage {
	if u == nil {
		return canon.Usage{}
	}
	out := canon.Usage{Input: u.PromptTokens, Output: u.CompletionTokens}
	if d := u.PromptTokensDetails; d != nil {
		out.CacheRead = d.CachedTokens
		out.Input -= d.CachedTokens
	}
	if d := u.CompletionTokensDetails; d != nil {
		out.Reasoning = d.ReasoningTokens
	}
	return out
}

func usageMap(u canon.Usage) map[string]any {
	p := u.Input + u.CacheRead + u.CacheWrite
	m := map[string]any{"prompt_tokens": p, "completion_tokens": u.Output, "total_tokens": p + u.Output}
	if u.CacheRead > 0 {
		m["prompt_tokens_details"] = map[string]any{"cached_tokens": u.CacheRead}
	}
	if u.Reasoning > 0 {
		m["completion_tokens_details"] = map[string]any{"reasoning_tokens": u.Reasoning}
	}
	return m
}

// ParseUsage extracts usage from a response body or stream chunk (pass-through accounting).
func ParseUsage(b []byte) (canon.Usage, bool) {
	var v struct {
		Usage *wireUsage `json:"usage"`
	}
	if json.Unmarshal(b, &v) != nil || v.Usage == nil {
		return canon.Usage{}, false
	}
	return v.Usage.canon(), true
}

func stopFrom(s string) string {
	switch s {
	case "length":
		return canon.StopMax
	case "tool_calls", "function_call":
		return canon.StopTool
	case "content_filter":
		return canon.StopRefusal
	}
	return canon.StopEnd
}

func finishFrom(s string) string {
	switch s {
	case canon.StopMax:
		return "length"
	case canon.StopTool:
		return "tool_calls"
	case canon.StopRefusal:
		return "content_filter"
	}
	return "stop"
}

type wireChoice struct {
	Message      *respMsg `json:"message"`
	Delta        *respMsg `json:"delta"`
	FinishReason string   `json:"finish_reason"`
}

type respMsg struct {
	Content          string     `json:"content"`
	ReasoningContent string     `json:"reasoning_content"`
	Reasoning        string     `json:"reasoning"`
	ToolCalls        []wireCall `json:"tool_calls"`
}

type wireResp struct {
	ID      string       `json:"id"`
	Model   string       `json:"model"`
	Choices []wireChoice `json:"choices"`
	Usage   *wireUsage   `json:"usage"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func DecodeResponse(body []byte) (*canon.Response, error) {
	var w wireResp
	if err := json.Unmarshal(body, &w); err != nil {
		return nil, err
	}
	if len(w.Choices) == 0 || w.Choices[0].Message == nil {
		return nil, errors.New("upstream response has no choices")
	}
	c, m := w.Choices[0], w.Choices[0].Message
	r := &canon.Response{ID: w.ID, Model: w.Model, StopReason: stopFrom(c.FinishReason), Usage: w.Usage.canon()}
	if t := m.ReasoningContent + m.Reasoning; t != "" {
		r.Blocks = append(r.Blocks, canon.Block{Type: canon.Thinking, Text: t})
	}
	if m.Content != "" {
		r.Blocks = append(r.Blocks, canon.Block{Type: canon.Text, Text: m.Content})
	}
	for _, tc := range m.ToolCalls {
		r.Blocks = append(r.Blocks, canon.Block{Type: canon.ToolUse, ID: tc.ID, Name: tc.Function.Name, Input: canon.ArgsJSON([]byte(tc.Function.Arguments))})
		r.StopReason = canon.StopTool
	}
	return r, nil
}

// DecodeStream reads an upstream chunk stream and emits canonical events.
func DecodeStream(rd io.Reader, emit func(canon.Event) error) error {
	var (
		started, finished bool
		open              = -1
		openType          string
		openCall          = -1
		next              int
		stop              string
		usage             canon.Usage
		sawTool           bool
	)
	closeBlock := func() error {
		if open < 0 {
			return nil
		}
		i := open
		open, openType, openCall = -1, "", -1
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
	delta := func(typ, ev, text string) error {
		if openType != typ {
			if err := openBlock(canon.Block{Type: typ}); err != nil {
				return err
			}
		}
		return emit(canon.Event{Type: ev, Index: open, Text: text})
	}
	err := sse.Read(rd, func(_, data string) error {
		if data == "[DONE]" {
			finished = true
			return nil
		}
		var w wireResp
		if err := json.Unmarshal([]byte(data), &w); err != nil {
			return nil // tolerate vendor noise
		}
		if w.Error != nil {
			return errors.New(w.Error.Message)
		}
		if !started {
			started = true
			if err := emit(canon.Event{Type: canon.EvStart, ID: w.ID, Model: w.Model}); err != nil {
				return err
			}
		}
		if w.Usage != nil {
			usage = w.Usage.canon()
		}
		if len(w.Choices) == 0 {
			return nil
		}
		c := w.Choices[0]
		if d := c.Delta; d != nil {
			if t := d.ReasoningContent + d.Reasoning; t != "" {
				if err := delta(canon.Thinking, canon.EvThinking, t); err != nil {
					return err
				}
			}
			if d.Content != "" {
				if err := delta(canon.Text, canon.EvText, d.Content); err != nil {
					return err
				}
			}
			for _, tc := range d.ToolCalls {
				idx := 0
				if tc.Index != nil {
					idx = *tc.Index
				}
				if openType != canon.ToolUse || openCall != idx {
					sawTool = true
					if err := openBlock(canon.Block{Type: canon.ToolUse, ID: tc.ID, Name: tc.Function.Name}); err != nil {
						return err
					}
					openCall = idx
				}
				if tc.Function.Arguments != "" {
					if err := emit(canon.Event{Type: canon.EvArgs, Index: open, Text: tc.Function.Arguments}); err != nil {
						return err
					}
				}
			}
		}
		if c.FinishReason != "" {
			stop = stopFrom(c.FinishReason)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !started || (stop == "" && !finished) {
		return io.ErrUnexpectedEOF
	}
	if err := closeBlock(); err != nil {
		return err
	}
	if sawTool && stop != canon.StopMax {
		stop = canon.StopTool
	}
	if stop == "" {
		stop = canon.StopEnd
	}
	return emit(canon.Event{Type: canon.EvStop, StopReason: stop, Usage: usage})
}

// EncodeResponse renders a non-streaming completion for the client.
func EncodeResponse(r *canon.Response) []byte {
	msg := map[string]any{"role": "assistant", "content": nil}
	var text, think string
	var calls []wireCall
	for _, b := range r.Blocks {
		switch b.Type {
		case canon.Text:
			text += b.Text
		case canon.Thinking:
			think += b.Text
		case canon.ToolUse:
			c := wireCall{ID: b.ID, Type: "function"}
			c.Function.Name, c.Function.Arguments = b.Name, ArgsString(b.Input)
			calls = append(calls, c)
		}
	}
	if text != "" {
		msg["content"] = text
	}
	if think != "" {
		msg["reasoning_content"] = think
	}
	if len(calls) > 0 {
		msg["tool_calls"] = calls
	}
	out, _ := json.Marshal(map[string]any{
		"id": r.ID, "object": "chat.completion", "created": time.Now().Unix(), "model": r.Model,
		"choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": finishFrom(r.StopReason)}},
		"usage":   usageMap(r.Usage),
	})
	return out
}

// StreamEncoder renders canonical events as chat.completion.chunk frames.
type StreamEncoder struct {
	IncludeUsage bool
	id, model    string
	created      int64
	calls        map[int]int
}

func (s *StreamEncoder) chunk(delta map[string]any, finish any) []byte {
	return sse.Frame("", map[string]any{"id": s.id, "object": "chat.completion.chunk", "created": s.created, "model": s.model,
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
}

func (s *StreamEncoder) Encode(e canon.Event) []byte {
	switch e.Type {
	case canon.EvStart:
		s.id, s.model, s.created, s.calls = e.ID, e.Model, time.Now().Unix(), map[int]int{}
		return s.chunk(map[string]any{"role": "assistant", "content": ""}, nil)
	case canon.EvText:
		return s.chunk(map[string]any{"content": e.Text}, nil)
	case canon.EvThinking:
		return s.chunk(map[string]any{"reasoning_content": e.Text}, nil)
	case canon.EvBlockStart:
		if e.Block.Type != canon.ToolUse {
			return nil
		}
		n := len(s.calls)
		s.calls[e.Index] = n
		return s.chunk(map[string]any{"tool_calls": []any{map[string]any{"index": n, "id": e.Block.ID, "type": "function",
			"function": map[string]any{"name": e.Block.Name, "arguments": ""}}}}, nil)
	case canon.EvArgs:
		return s.chunk(map[string]any{"tool_calls": []any{map[string]any{"index": s.calls[e.Index],
			"function": map[string]any{"arguments": e.Text}}}}, nil)
	case canon.EvStop:
		out := s.chunk(map[string]any{}, finishFrom(e.StopReason))
		if s.IncludeUsage {
			out = append(out, sse.Frame("", map[string]any{"id": s.id, "object": "chat.completion.chunk", "created": s.created,
				"model": s.model, "choices": []any{}, "usage": usageMap(e.Usage)})...)
		}
		return append(out, sse.Frame("", "[DONE]")...)
	case canon.EvError:
		return sse.Frame("", map[string]any{"error": map[string]any{"message": e.Text, "type": "upstream_error"}})
	}
	return nil
}
