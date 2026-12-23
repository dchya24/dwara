// Package responses converts the OpenAI Responses API (client side only; it is
// stateless here, so previous_response_id is rejected).
package responses

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dchya24/ai-gateway/internal/canon"
	"github.com/dchya24/ai-gateway/internal/format/openai"
	"github.com/dchya24/ai-gateway/internal/format/sse"
)

var ErrStateful = errors.New("previous_response_id is not supported: this gateway is stateless, send the full input instead")

type wireItem struct {
	Type      string          `json:"type"`
	Role      string          `json:"role"`
	Content   json.RawMessage `json:"content"`
	CallID    string          `json:"call_id"`
	Name      string          `json:"name"`
	Arguments string          `json:"arguments"`
	Input     string          `json:"input"`
	Output    json.RawMessage `json:"output"`
}

type wirePart struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	ImageURL string `json:"image_url"`
}

func parts(raw json.RawMessage) ([]canon.Block, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []canon.Block{{Type: canon.Text, Text: s}}, nil
	}
	var ps []wirePart
	if err := json.Unmarshal(raw, &ps); err != nil {
		return nil, errors.New("invalid content")
	}
	var out []canon.Block
	for _, p := range ps {
		switch p.Type {
		case "input_text", "output_text", "text", "summary_text":
			out = append(out, canon.Block{Type: canon.Text, Text: p.Text})
		case "input_image":
			out = append(out, openai.ImageBlock(p.ImageURL))
		case "refusal":
		default:
			return nil, fmt.Errorf("unsupported content part %q", p.Type)
		}
	}
	return out, nil
}

func DecodeRequest(body []byte) (*canon.Request, error) {
	var w struct {
		Model        string          `json:"model"`
		Instructions string          `json:"instructions"`
		Input        json.RawMessage `json:"input"`
		Tools        []struct {
			Type        string          `json:"type"`
			Name        string          `json:"name"`
			Description string          `json:"description"`
			Parameters  json.RawMessage `json:"parameters"`
		} `json:"tools"`
		ToolChoice json.RawMessage `json:"tool_choice"`
		Parallel   *bool           `json:"parallel_tool_calls"`
		MaxOutput  int             `json:"max_output_tokens"`
		Temp       *float64        `json:"temperature"`
		TopP       *float64        `json:"top_p"`
		Stream     bool            `json:"stream"`
		Reasoning  *struct {
			Effort string `json:"effort"`
		} `json:"reasoning"`
		Previous string `json:"previous_response_id"`
	}
	if err := json.Unmarshal(body, &w); err != nil {
		return nil, err
	}
	if w.Previous != "" {
		return nil, ErrStateful
	}
	r := &canon.Request{Model: w.Model, MaxTokens: w.MaxOutput, Temperature: w.Temp, TopP: w.TopP, Stream: w.Stream, ParallelTools: w.Parallel}
	if w.Reasoning != nil {
		r.Effort = w.Reasoning.Effort
	}
	if w.Instructions != "" {
		r.System = []canon.Block{{Type: canon.Text, Text: w.Instructions}}
	}
	var items []wireItem
	var str string
	if json.Unmarshal(w.Input, &str) == nil {
		r.Messages = []canon.Message{{Role: "user", Blocks: []canon.Block{{Type: canon.Text, Text: str}}}}
	} else if err := json.Unmarshal(w.Input, &items); err != nil {
		return nil, errors.New("input must be a string or an array of items")
	}
	for _, it := range items {
		switch it.Type {
		case "", "message":
			bs, err := parts(it.Content)
			if err != nil {
				return nil, err
			}
			switch it.Role {
			case "system", "developer":
				r.System = append(r.System, bs...)
			case "assistant":
				r.Messages = openai.AppendMessage(r.Messages, "assistant", bs...)
			default:
				r.Messages = openai.AppendMessage(r.Messages, "user", bs...)
			}
		case "function_call":
			r.Messages = openai.AppendMessage(r.Messages, "assistant",
				canon.Block{Type: canon.ToolUse, ID: it.CallID, Name: it.Name, Input: canon.ArgsJSON([]byte(it.Arguments))})
		case "custom_tool_call":
			in, _ := json.Marshal(map[string]string{"input": it.Input})
			r.Messages = openai.AppendMessage(r.Messages, "assistant",
				canon.Block{Type: canon.ToolUse, ID: it.CallID, Name: it.Name, Input: in, Custom: true})
		case "function_call_output", "custom_tool_call_output":
			bs, err := parts(it.Output)
			if err != nil {
				return nil, err
			}
			r.Messages = openai.AppendMessage(r.Messages, "user", canon.Block{Type: canon.ToolResult, ToolUseID: it.CallID, Content: bs})
		}
		// reasoning items carry no portable content and are dropped.
	}
	for _, t := range w.Tools {
		switch t.Type {
		case "function":
			r.Tools = append(r.Tools, canon.Tool{Name: t.Name, Description: t.Description, Schema: t.Parameters})
		case "custom":
			r.Tools = append(r.Tools, canon.Tool{Name: t.Name, Description: t.Description, Custom: true,
				Schema: json.RawMessage(`{"type":"object","properties":{"input":{"type":"string","description":"Raw tool input"}},"required":["input"]}`)})
		}
	}
	if len(w.ToolChoice) > 0 {
		var s string
		if json.Unmarshal(w.ToolChoice, &s) == nil {
			if s == "required" {
				s = "any"
			}
			r.ToolChoice = &canon.ToolChoice{Type: s}
		} else {
			var o struct{ Name string }
			if json.Unmarshal(w.ToolChoice, &o) == nil && o.Name != "" {
				r.ToolChoice = &canon.ToolChoice{Type: "tool", Name: o.Name}
			}
		}
	}
	return r, nil
}

// CustomInput unwraps the {"input": "..."} envelope used for freeform tools.
func CustomInput(args []byte) string {
	var v struct{ Input string }
	if json.Unmarshal(args, &v) == nil {
		return v.Input
	}
	return strings.TrimSpace(string(args))
}

// Encoder renders canonical events/responses as Responses API payloads.
type Encoder struct {
	Custom map[string]bool // names of freeform tools

	id, model string
	created   int64
	seq       int
	output    []any
	open      *openItem
}

type openItem struct {
	block canon.Block
	id    string
	index int
	buf   strings.Builder
}

func (e *Encoder) ev(typ string, m map[string]any) []byte {
	m["type"], m["sequence_number"] = typ, e.seq
	e.seq++
	return sse.Frame(typ, m)
}

func (e *Encoder) response(status string, u *canon.Usage, extra map[string]any) map[string]any {
	out := e.output
	if out == nil {
		out = []any{}
	}
	r := map[string]any{"id": e.id, "object": "response", "created_at": e.created, "status": status, "model": e.model, "output": out}
	if u != nil {
		in := u.Input + u.CacheRead + u.CacheWrite
		r["usage"] = map[string]any{"input_tokens": in, "output_tokens": u.Output, "total_tokens": in + u.Output,
			"input_tokens_details":  map[string]any{"cached_tokens": u.CacheRead},
			"output_tokens_details": map[string]any{"reasoning_tokens": u.Reasoning}}
	}
	for k, v := range extra {
		r[k] = v
	}
	return r
}

func (e *Encoder) start(id, model string) {
	e.id, e.model, e.created = "resp_"+strings.TrimPrefix(id, "resp_"), model, time.Now().Unix()
}

func (e *Encoder) item(o *openItem, status string) map[string]any {
	text := o.buf.String()
	switch o.block.Type {
	case canon.Text:
		content := []any{}
		if status == "completed" {
			content = []any{map[string]any{"type": "output_text", "text": text, "annotations": []any{}}}
		}
		return map[string]any{"type": "message", "id": o.id, "role": "assistant", "status": status, "content": content}
	case canon.Thinking:
		summary := []any{}
		if status == "completed" {
			summary = []any{map[string]any{"type": "summary_text", "text": text}}
		}
		return map[string]any{"type": "reasoning", "id": o.id, "summary": summary}
	default:
		if e.Custom[o.block.Name] {
			in := ""
			if status == "completed" {
				in = CustomInput([]byte(text))
			}
			return map[string]any{"type": "custom_tool_call", "id": o.id, "call_id": o.block.ID, "name": o.block.Name, "input": in, "status": status}
		}
		if status == "completed" && text == "" {
			text = "{}"
		}
		return map[string]any{"type": "function_call", "id": o.id, "call_id": o.block.ID, "name": o.block.Name, "arguments": text, "status": status}
	}
}

func (e *Encoder) Encode(ev canon.Event) []byte {
	var out []byte
	switch ev.Type {
	case canon.EvStart:
		e.start(ev.ID, ev.Model)
		out = e.ev("response.created", map[string]any{"response": e.response("in_progress", nil, nil)})
		return append(out, e.ev("response.in_progress", map[string]any{"response": e.response("in_progress", nil, nil)})...)
	case canon.EvBlockStart:
		t := ev.Block.Type
		if t != canon.Text && t != canon.Thinking && t != canon.ToolUse {
			return nil
		}
		prefix := map[string]string{canon.Text: "msg", canon.Thinking: "rs", canon.ToolUse: "fc"}[t]
		o := &openItem{block: ev.Block, id: fmt.Sprintf("%s_%s_%d", prefix, strings.TrimPrefix(e.id, "resp_"), len(e.output)), index: len(e.output)}
		e.open = o
		out = e.ev("response.output_item.added", map[string]any{"output_index": o.index, "item": e.item(o, "in_progress")})
		switch t {
		case canon.Text:
			out = append(out, e.ev("response.content_part.added", map[string]any{"item_id": o.id, "output_index": o.index, "content_index": 0,
				"part": map[string]any{"type": "output_text", "text": "", "annotations": []any{}}})...)
		case canon.Thinking:
			out = append(out, e.ev("response.reasoning_summary_part.added", map[string]any{"item_id": o.id, "output_index": o.index, "summary_index": 0,
				"part": map[string]any{"type": "summary_text", "text": ""}})...)
		}
		return out
	case canon.EvText, canon.EvThinking, canon.EvArgs:
		o := e.open
		if o == nil {
			return nil
		}
		o.buf.WriteString(ev.Text)
		m := map[string]any{"item_id": o.id, "output_index": o.index, "delta": ev.Text}
		switch ev.Type {
		case canon.EvText:
			m["content_index"] = 0
			return e.ev("response.output_text.delta", m)
		case canon.EvThinking:
			m["summary_index"] = 0
			return e.ev("response.reasoning_summary_text.delta", m)
		}
		if e.Custom[o.block.Name] {
			return nil // unwrapped and sent once complete
		}
		return e.ev("response.function_call_arguments.delta", m)
	case canon.EvBlockStop:
		o := e.open
		if o == nil {
			return nil
		}
		e.open = nil
		text := o.buf.String()
		base := func(m map[string]any) map[string]any {
			m["item_id"], m["output_index"] = o.id, o.index
			return m
		}
		switch o.block.Type {
		case canon.Text:
			out = e.ev("response.output_text.done", base(map[string]any{"content_index": 0, "text": text}))
			out = append(out, e.ev("response.content_part.done", base(map[string]any{"content_index": 0,
				"part": map[string]any{"type": "output_text", "text": text, "annotations": []any{}}}))...)
		case canon.Thinking:
			out = e.ev("response.reasoning_summary_text.done", base(map[string]any{"summary_index": 0, "text": text}))
			out = append(out, e.ev("response.reasoning_summary_part.done", base(map[string]any{"summary_index": 0,
				"part": map[string]any{"type": "summary_text", "text": text}}))...)
		default:
			if e.Custom[o.block.Name] {
				in := CustomInput([]byte(text))
				out = e.ev("response.custom_tool_call_input.delta", base(map[string]any{"delta": in}))
				out = append(out, e.ev("response.custom_tool_call_input.done", base(map[string]any{"input": in}))...)
			} else {
				if text == "" {
					text = "{}"
				}
				out = e.ev("response.function_call_arguments.done", base(map[string]any{"arguments": text}))
			}
		}
		item := e.item(o, "completed")
		e.output = append(e.output, item)
		return append(out, e.ev("response.output_item.done", map[string]any{"output_index": o.index, "item": item})...)
	case canon.EvStop:
		if ev.StopReason == canon.StopMax {
			return e.ev("response.incomplete", map[string]any{"response": e.response("incomplete", &ev.Usage,
				map[string]any{"incomplete_details": map[string]any{"reason": "max_output_tokens"}})})
		}
		return e.ev("response.completed", map[string]any{"response": e.response("completed", &ev.Usage, nil)})
	case canon.EvError:
		return e.ev("response.failed", map[string]any{"response": e.response("failed", nil,
			map[string]any{"error": map[string]any{"code": "upstream_error", "message": ev.Text}})})
	}
	return nil
}

// EncodeResponse renders a non-streaming response object.
func (e *Encoder) EncodeResponse(r *canon.Response) []byte {
	e.start(r.ID, r.Model)
	for i, b := range r.Blocks {
		if b.Type != canon.Text && b.Type != canon.Thinking && b.Type != canon.ToolUse {
			continue
		}
		o := &openItem{block: b, id: fmt.Sprintf("item_%s_%d", strings.TrimPrefix(e.id, "resp_"), i)}
		if b.Type == canon.ToolUse {
			o.buf.WriteString(openai.ArgsString(b.Input))
		} else {
			o.buf.WriteString(b.Text)
		}
		e.output = append(e.output, e.item(o, "completed"))
	}
	status := "completed"
	if r.StopReason == canon.StopMax {
		status = "incomplete"
	}
	out, _ := json.Marshal(e.response(status, &r.Usage, nil))
	return out
}
