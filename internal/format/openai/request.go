// Package openai converts OpenAI Chat Completions payloads to and from canon.
package openai

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/dchya24/ai-gateway/internal/canon"
)

type wireMsg struct {
	Role             string          `json:"role"`
	Content          json.RawMessage `json:"content,omitempty"`
	ReasoningContent string          `json:"reasoning_content,omitempty"`
	ToolCalls        []wireCall      `json:"tool_calls,omitempty"`
	ToolCallID       string          `json:"tool_call_id,omitempty"`
}

type wireCall struct {
	Index    *int   `json:"index,omitempty"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type wirePart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL *struct {
		URL string `json:"url"`
	} `json:"image_url,omitempty"`
}

type wireTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description,omitempty"`
		Parameters  json.RawMessage `json:"parameters,omitempty"`
	} `json:"function"`
}

type wireReq struct {
	Model               string          `json:"model"`
	Messages            []wireMsg       `json:"messages"`
	Tools               []wireTool      `json:"tools,omitempty"`
	ToolChoice          json.RawMessage `json:"tool_choice,omitempty"`
	ParallelToolCalls   *bool           `json:"parallel_tool_calls,omitempty"`
	MaxTokens           int             `json:"max_tokens,omitempty"`
	MaxCompletionTokens int             `json:"max_completion_tokens,omitempty"`
	Temperature         *float64        `json:"temperature,omitempty"`
	TopP                *float64        `json:"top_p,omitempty"`
	Stop                json.RawMessage `json:"stop,omitempty"`
	Stream              bool            `json:"stream,omitempty"`
	StreamOptions       map[string]any  `json:"stream_options,omitempty"`
	ReasoningEffort     string          `json:"reasoning_effort,omitempty"`
	User                string          `json:"user,omitempty"`
}

// ImageBlock parses a data: URL into base64 form, otherwise keeps the URL.
func ImageBlock(url string) canon.Block {
	if rest, ok := strings.CutPrefix(url, "data:"); ok {
		if meta, data, ok := strings.Cut(rest, ","); ok {
			return canon.Block{Type: canon.Image, MediaType: strings.TrimSuffix(meta, ";base64"), Data: data}
		}
	}
	return canon.Block{Type: canon.Image, URL: url}
}

// ImageURL is the inverse of ImageBlock.
func ImageURL(b canon.Block) string {
	if b.Data != "" {
		return "data:" + b.MediaType + ";base64," + b.Data
	}
	return b.URL
}

func parseContent(raw json.RawMessage) ([]canon.Block, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if s == "" {
			return nil, nil
		}
		return []canon.Block{{Type: canon.Text, Text: s}}, nil
	}
	var parts []wirePart
	if err := json.Unmarshal(raw, &parts); err != nil {
		return nil, errors.New("content must be a string or an array of parts")
	}
	var out []canon.Block
	for _, p := range parts {
		switch p.Type {
		case "text":
			out = append(out, canon.Block{Type: canon.Text, Text: p.Text})
		case "image_url":
			if p.ImageURL != nil {
				out = append(out, ImageBlock(p.ImageURL.URL))
			}
		default:
			return nil, fmt.Errorf("unsupported content part %q", p.Type)
		}
	}
	return out, nil
}

// AppendMessage merges consecutive messages with the same role.
func AppendMessage(ms []canon.Message, role string, blocks ...canon.Block) []canon.Message {
	if len(blocks) == 0 {
		return ms
	}
	if n := len(ms); n > 0 && ms[n-1].Role == role {
		ms[n-1].Blocks = append(ms[n-1].Blocks, blocks...)
		return ms
	}
	return append(ms, canon.Message{Role: role, Blocks: blocks})
}

func DecodeRequest(body []byte) (*canon.Request, error) {
	var w wireReq
	if err := json.Unmarshal(body, &w); err != nil {
		return nil, err
	}
	r := &canon.Request{Model: w.Model, Temperature: w.Temperature, TopP: w.TopP, Stream: w.Stream,
		Effort: w.ReasoningEffort, ParallelTools: w.ParallelToolCalls, User: w.User, MaxTokens: w.MaxTokens}
	if w.MaxCompletionTokens > 0 {
		r.MaxTokens = w.MaxCompletionTokens
	}
	if len(w.Stop) > 0 {
		var one string
		if json.Unmarshal(w.Stop, &one) == nil {
			if one != "" {
				r.Stop = []string{one}
			}
		} else if err := json.Unmarshal(w.Stop, &r.Stop); err != nil {
			return nil, errors.New("invalid stop")
		}
	}
	for _, m := range w.Messages {
		blocks, err := parseContent(m.Content)
		if err != nil {
			return nil, err
		}
		switch m.Role {
		case "system", "developer":
			r.System = append(r.System, blocks...)
		case "tool", "function":
			r.Messages = AppendMessage(r.Messages, "user", canon.Block{Type: canon.ToolResult, ToolUseID: m.ToolCallID, Content: blocks})
		case "assistant":
			var out []canon.Block
			if m.ReasoningContent != "" {
				out = append(out, canon.Block{Type: canon.Thinking, Text: m.ReasoningContent})
			}
			out = append(out, blocks...)
			for _, c := range m.ToolCalls {
				out = append(out, canon.Block{Type: canon.ToolUse, ID: c.ID, Name: c.Function.Name, Input: canon.ArgsJSON([]byte(c.Function.Arguments))})
			}
			r.Messages = AppendMessage(r.Messages, "assistant", out...)
		case "user":
			r.Messages = AppendMessage(r.Messages, "user", blocks...)
		default:
			return nil, fmt.Errorf("unsupported role %q", m.Role)
		}
	}
	for _, t := range w.Tools {
		if t.Type != "function" && t.Type != "" {
			continue
		}
		r.Tools = append(r.Tools, canon.Tool{Name: t.Function.Name, Description: t.Function.Description, Schema: t.Function.Parameters})
	}
	if len(w.ToolChoice) > 0 {
		var s string
		if json.Unmarshal(w.ToolChoice, &s) == nil {
			switch s {
			case "required":
				r.ToolChoice = &canon.ToolChoice{Type: "any"}
			case "none", "auto":
				r.ToolChoice = &canon.ToolChoice{Type: s}
			}
		} else {
			var o struct {
				Function struct{ Name string } `json:"function"`
			}
			if json.Unmarshal(w.ToolChoice, &o) == nil && o.Function.Name != "" {
				r.ToolChoice = &canon.ToolChoice{Type: "tool", Name: o.Function.Name}
			}
		}
	}
	return r, nil
}

func jsonStr(s string) json.RawMessage { b, _ := json.Marshal(s); return b }

func contentJSON(blocks []canon.Block) json.RawMessage {
	if len(blocks) == 1 && blocks[0].Type == canon.Text {
		return jsonStr(blocks[0].Text)
	}
	parts := []map[string]any{}
	for _, b := range blocks {
		switch b.Type {
		case canon.Text:
			parts = append(parts, map[string]any{"type": "text", "text": b.Text})
		case canon.Image:
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": ImageURL(b)}})
		}
	}
	if len(parts) == 0 {
		return jsonStr("")
	}
	out, _ := json.Marshal(parts)
	return out
}

// ArgsString renders tool input as the string OpenAI formats expect.
func ArgsString(in json.RawMessage) string {
	if len(in) == 0 {
		return "{}"
	}
	return string(in)
}

func joinText(blocks []canon.Block) string {
	var sb strings.Builder
	for _, b := range blocks {
		if b.Type == canon.Text {
			if sb.Len() > 0 {
				sb.WriteString("\n")
			}
			sb.WriteString(b.Text)
		}
	}
	return sb.String()
}

// EncodeRequest renders the upstream Chat Completions body.
func EncodeRequest(r *canon.Request) ([]byte, error) {
	w := wireReq{Model: r.Model, Temperature: r.Temperature, TopP: r.TopP, Stream: r.Stream,
		MaxTokens: r.MaxTokens, ParallelToolCalls: r.ParallelTools, User: r.User, ReasoningEffort: r.Effort}
	if w.ReasoningEffort == "" {
		w.ReasoningEffort = canon.EffortFromBudget(r.ThinkBudget)
	}
	if r.Stream {
		w.StreamOptions = map[string]any{"include_usage": true}
	}
	if len(r.Stop) > 0 {
		w.Stop, _ = json.Marshal(r.Stop)
	}
	if s := joinText(r.System); s != "" {
		w.Messages = append(w.Messages, wireMsg{Role: "system", Content: jsonStr(s)})
	}
	for _, m := range r.Messages {
		if m.Role == "assistant" {
			msg := wireMsg{Role: "assistant"}
			var text []canon.Block
			for _, b := range m.Blocks {
				switch b.Type {
				case canon.Text:
					text = append(text, b)
				case canon.Thinking:
					msg.ReasoningContent += b.Text
				case canon.ToolUse:
					c := wireCall{ID: b.ID, Type: "function"}
					c.Function.Name, c.Function.Arguments = b.Name, ArgsString(b.Input)
					msg.ToolCalls = append(msg.ToolCalls, c)
				}
			}
			if s := joinText(text); s != "" {
				msg.Content = jsonStr(s)
			}
			w.Messages = append(w.Messages, msg)
			continue
		}
		var rest, images []canon.Block
		for _, b := range m.Blocks {
			if b.Type != canon.ToolResult {
				rest = append(rest, b)
				continue
			}
			text := joinText(b.Content)
			if b.IsError && !strings.HasPrefix(text, "Error") {
				text = "Error: " + text
			}
			w.Messages = append(w.Messages, wireMsg{Role: "tool", ToolCallID: b.ToolUseID, Content: jsonStr(text)})
			// Tool messages are text-only; forward images in a following user turn.
			for _, c := range b.Content {
				if c.Type == canon.Image {
					images = append(images, c)
				}
			}
		}
		if rest = append(images, rest...); len(rest) > 0 {
			w.Messages = append(w.Messages, wireMsg{Role: "user", Content: contentJSON(rest)})
		}
	}
	for _, t := range r.Tools {
		var wt wireTool
		wt.Type = "function"
		wt.Function.Name, wt.Function.Description, wt.Function.Parameters = t.Name, t.Description, t.Schema
		w.Tools = append(w.Tools, wt)
	}
	if tc := r.ToolChoice; tc != nil && len(w.Tools) > 0 {
		switch tc.Type {
		case "any":
			w.ToolChoice = jsonStr("required")
		case "tool":
			w.ToolChoice, _ = json.Marshal(map[string]any{"type": "function", "function": map[string]any{"name": tc.Name}})
		default:
			w.ToolChoice = jsonStr(tc.Type)
		}
	}
	return json.Marshal(w)
}
