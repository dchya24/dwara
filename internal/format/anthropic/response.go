package anthropic

import (
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/dchya24/ai-gateway/internal/canon"
	"github.com/dchya24/ai-gateway/internal/format/sse"
)

type wireUsage struct {
	Input      int `json:"input_tokens"`
	Output     int `json:"output_tokens"`
	CacheRead  int `json:"cache_read_input_tokens"`
	CacheWrite int `json:"cache_creation_input_tokens"`
}

// merge overlays non-zero fields; streams report usage in two halves.
func (u *wireUsage) merge(into *canon.Usage) {
	if u == nil {
		return
	}
	if u.Input > 0 {
		into.Input = u.Input
	}
	if u.Output > 0 {
		into.Output = u.Output
	}
	if u.CacheRead > 0 {
		into.CacheRead = u.CacheRead
	}
	if u.CacheWrite > 0 {
		into.CacheWrite = u.CacheWrite
	}
}

// ParseUsage reads usage from a response body or stream event (pass-through accounting).
func ParseUsage(b []byte, into *canon.Usage) {
	var v struct {
		Usage   *wireUsage `json:"usage"`
		Message *struct {
			Usage *wireUsage `json:"usage"`
		} `json:"message"`
	}
	if json.Unmarshal(b, &v) != nil {
		return
	}
	v.Usage.merge(into)
	if v.Message != nil {
		v.Message.Usage.merge(into)
	}
}

func usageMap(u canon.Usage) map[string]any {
	return map[string]any{"input_tokens": u.Input, "output_tokens": u.Output,
		"cache_read_input_tokens": u.CacheRead, "cache_creation_input_tokens": u.CacheWrite}
}

func DecodeResponse(body []byte) (*canon.Response, error) {
	var w struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Type    string          `json:"type"`
		Content json.RawMessage `json:"content"`
		Stop    string          `json:"stop_reason"`
		Usage   *wireUsage      `json:"usage"`
	}
	if err := json.Unmarshal(body, &w); err != nil {
		return nil, err
	}
	if w.Type != "message" {
		return nil, errors.New("upstream response is not a message")
	}
	bs, err := decodeBlocks(w.Content)
	if err != nil {
		return nil, err
	}
	r := &canon.Response{ID: w.ID, Model: w.Model, Blocks: bs, StopReason: w.Stop}
	w.Usage.merge(&r.Usage)
	return r, nil
}

// DecodeStream reads an upstream Messages stream and emits canonical events.
func DecodeStream(rd io.Reader, emit func(canon.Event) error) error {
	var usage canon.Usage
	var stop string
	var done bool
	err := sse.Read(rd, func(_, data string) error {
		var ev struct {
			Type    string `json:"type"`
			Index   int    `json:"index"`
			Message *struct {
				ID    string     `json:"id"`
				Model string     `json:"model"`
				Usage *wireUsage `json:"usage"`
			} `json:"message"`
			Block *wireBlock `json:"content_block"`
			Delta *struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				Signature   string `json:"signature"`
				PartialJSON string `json:"partial_json"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			Usage *wireUsage `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			return nil
		}
		switch ev.Type {
		case "message_start":
			if ev.Message != nil {
				ev.Message.Usage.merge(&usage)
				return emit(canon.Event{Type: canon.EvStart, ID: ev.Message.ID, Model: ev.Message.Model, Usage: usage})
			}
		case "content_block_start":
			if b := ev.Block; b != nil {
				switch b.Type {
				case canon.Text, canon.Thinking, canon.ToolUse, canon.RedactedThinking:
					return emit(canon.Event{Type: canon.EvBlockStart, Index: ev.Index,
						Block: canon.Block{Type: b.Type, ID: b.ID, Name: b.Name, Signature: b.Data}})
				}
			}
		case "content_block_delta":
			if d := ev.Delta; d != nil {
				switch d.Type {
				case "text_delta":
					return emit(canon.Event{Type: canon.EvText, Index: ev.Index, Text: d.Text})
				case "thinking_delta":
					return emit(canon.Event{Type: canon.EvThinking, Index: ev.Index, Text: d.Thinking})
				case "signature_delta":
					return emit(canon.Event{Type: canon.EvSignature, Index: ev.Index, Text: d.Signature})
				case "input_json_delta":
					return emit(canon.Event{Type: canon.EvArgs, Index: ev.Index, Text: d.PartialJSON})
				}
			}
		case "content_block_stop":
			return emit(canon.Event{Type: canon.EvBlockStop, Index: ev.Index})
		case "message_delta":
			ev.Usage.merge(&usage)
			if ev.Delta != nil {
				stop = ev.Delta.StopReason
			}
		case "message_stop":
			done = true
			return emit(canon.Event{Type: canon.EvStop, StopReason: stop, Usage: usage})
		case "ping":
			return emit(canon.Event{Type: canon.EvPing})
		case "error":
			if ev.Error != nil {
				return errors.New(ev.Error.Message)
			}
			return errors.New("upstream stream error")
		}
		return nil
	})
	if err == nil && !done {
		err = io.ErrUnexpectedEOF
	}
	return err
}

// MessageID ensures the id looks like an Anthropic message id.
func MessageID(id string) string {
	if strings.HasPrefix(id, "msg_") {
		return id
	}
	return "msg_" + SafeID(id)
}

// EncodeResponse renders a non-streaming message for the client.
func EncodeResponse(r *canon.Response) []byte {
	content := []any{}
	for _, b := range r.Blocks {
		switch b.Type {
		case canon.Text:
			content = append(content, map[string]any{"type": "text", "text": b.Text})
		case canon.Thinking:
			content = append(content, map[string]any{"type": "thinking", "thinking": b.Text, "signature": b.Signature})
		case canon.RedactedThinking:
			content = append(content, map[string]any{"type": b.Type, "data": b.Signature})
		case canon.ToolUse:
			in := b.Input
			if len(in) == 0 {
				in = json.RawMessage("{}")
			}
			content = append(content, map[string]any{"type": "tool_use", "id": SafeID(b.ID), "name": b.Name, "input": in})
		}
	}
	out, _ := json.Marshal(map[string]any{"id": MessageID(r.ID), "type": "message", "role": "assistant", "model": r.Model,
		"content": content, "stop_reason": r.StopReason, "stop_sequence": nil, "usage": usageMap(r.Usage)})
	return out
}

// StreamEncoder renders canonical events as Messages stream frames.
type StreamEncoder struct{}

func frame(typ string, m map[string]any) []byte {
	m["type"] = typ
	return sse.Frame(typ, m)
}

func (StreamEncoder) Encode(e canon.Event) []byte {
	switch e.Type {
	case canon.EvStart:
		return frame("message_start", map[string]any{"message": map[string]any{"id": MessageID(e.ID), "type": "message",
			"role": "assistant", "model": e.Model, "content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": usageMap(e.Usage)}})
	case canon.EvBlockStart:
		var b map[string]any
		switch e.Block.Type {
		case canon.Text:
			b = map[string]any{"type": "text", "text": ""}
		case canon.Thinking:
			b = map[string]any{"type": "thinking", "thinking": "", "signature": ""}
		case canon.RedactedThinking:
			b = map[string]any{"type": e.Block.Type, "data": e.Block.Signature}
		case canon.ToolUse:
			b = map[string]any{"type": "tool_use", "id": SafeID(e.Block.ID), "name": e.Block.Name, "input": map[string]any{}}
		default:
			return nil
		}
		return frame("content_block_start", map[string]any{"index": e.Index, "content_block": b})
	case canon.EvText, canon.EvThinking, canon.EvSignature, canon.EvArgs:
		d := map[string]map[string]any{
			canon.EvText:      {"type": "text_delta", "text": e.Text},
			canon.EvThinking:  {"type": "thinking_delta", "thinking": e.Text},
			canon.EvSignature: {"type": "signature_delta", "signature": e.Text},
			canon.EvArgs:      {"type": "input_json_delta", "partial_json": e.Text},
		}[e.Type]
		return frame("content_block_delta", map[string]any{"index": e.Index, "delta": d})
	case canon.EvBlockStop:
		return frame("content_block_stop", map[string]any{"index": e.Index})
	case canon.EvStop:
		out := frame("message_delta", map[string]any{"delta": map[string]any{"stop_reason": e.StopReason, "stop_sequence": nil}, "usage": usageMap(e.Usage)})
		return append(out, frame("message_stop", map[string]any{})...)
	case canon.EvPing:
		return frame("ping", map[string]any{})
	case canon.EvError:
		return frame("error", map[string]any{"error": map[string]any{"type": "api_error", "message": e.Text}})
	}
	return nil
}
