// Package anthropic converts Anthropic Messages payloads to and from canon.
package anthropic

import (
	"encoding/json"
	"errors"
	"regexp"

	"github.com/dchya24/ai-gateway/internal/canon"
)

const defaultMaxTokens = 8192

type wireSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

type wireBlock struct {
	Type         string          `json:"type"`
	Text         *string         `json:"text,omitempty"`
	Thinking     *string         `json:"thinking,omitempty"`
	Signature    string          `json:"signature,omitempty"`
	Data         string          `json:"data,omitempty"`
	Source       *wireSource     `json:"source,omitempty"`
	ID           string          `json:"id,omitempty"`
	Name         string          `json:"name,omitempty"`
	Input        json.RawMessage `json:"input,omitempty"`
	ToolUseID    string          `json:"tool_use_id,omitempty"`
	Content      json.RawMessage `json:"content,omitempty"`
	IsError      bool            `json:"is_error,omitempty"`
	CacheControl json.RawMessage `json:"cache_control,omitempty"`
}

type wireMsg struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type wireTool struct {
	Type         string          `json:"type,omitempty"`
	Name         string          `json:"name"`
	Description  string          `json:"description,omitempty"`
	InputSchema  json.RawMessage `json:"input_schema,omitempty"`
	CacheControl json.RawMessage `json:"cache_control,omitempty"`
}

type wireReq struct {
	Model      string          `json:"model"`
	System     json.RawMessage `json:"system,omitempty"`
	Messages   []wireMsg       `json:"messages"`
	Tools      []wireTool      `json:"tools,omitempty"`
	ToolChoice *struct {
		Type                   string `json:"type"`
		Name                   string `json:"name,omitempty"`
		DisableParallelToolUse bool   `json:"disable_parallel_tool_use,omitempty"`
	} `json:"tool_choice,omitempty"`
	MaxTokens   int      `json:"max_tokens"`
	Temperature *float64 `json:"temperature,omitempty"`
	TopP        *float64 `json:"top_p,omitempty"`
	Stop        []string `json:"stop_sequences,omitempty"`
	Stream      bool     `json:"stream,omitempty"`
	Thinking    *struct {
		Type         string `json:"type"`
		BudgetTokens int    `json:"budget_tokens,omitempty"`
	} `json:"thinking,omitempty"`
	OutputConfig *struct {
		Effort string `json:"effort,omitempty"`
	} `json:"output_config,omitempty"`
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func decodeBlocks(raw json.RawMessage) ([]canon.Block, error) { return decodeContent(raw, false) }

func decodeContent(raw json.RawMessage, nested bool) ([]canon.Block, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []canon.Block{{Type: canon.Text, Text: s}}, nil
	}
	var bs []wireBlock
	if err := json.Unmarshal(raw, &bs); err != nil {
		return nil, errors.New("content must be a string or an array of blocks")
	}
	var out []canon.Block
	for _, b := range bs {
		c := canon.Block{Type: b.Type, CacheControl: b.CacheControl}
		switch b.Type {
		case canon.Text:
			c.Text = deref(b.Text)
		case canon.Thinking:
			c.Text, c.Signature = deref(b.Thinking), b.Signature
		case canon.RedactedThinking:
			c.Signature = b.Data
		case canon.Image:
			if b.Source != nil {
				c.MediaType, c.Data, c.URL = b.Source.MediaType, b.Source.Data, b.Source.URL
			}
		case canon.ToolUse:
			c.ID, c.Name, c.Input = b.ID, b.Name, b.Input
		case canon.ToolResult:
			if nested {
				// Recursing would re-parse the remainder at every level.
				return nil, errors.New("tool_result cannot contain tool_result")
			}
			c.ToolUseID, c.IsError = b.ToolUseID, b.IsError
			inner, err := decodeContent(b.Content, true)
			if err != nil {
				return nil, err
			}
			c.Content = inner
		default:
			continue // server tools and unknown blocks cannot be translated
		}
		out = append(out, c)
	}
	return out, nil
}

func DecodeRequest(body []byte) (*canon.Request, error) {
	var w wireReq
	if err := json.Unmarshal(body, &w); err != nil {
		return nil, err
	}
	r := &canon.Request{Model: w.Model, MaxTokens: w.MaxTokens, Temperature: w.Temperature, TopP: w.TopP, Stop: w.Stop, Stream: w.Stream}
	var err error
	if r.System, err = decodeBlocks(w.System); err != nil {
		return nil, err
	}
	for _, m := range w.Messages {
		bs, err := decodeBlocks(m.Content)
		if err != nil {
			return nil, err
		}
		if m.Role == "system" {
			r.System = append(r.System, bs...)
			continue
		}
		r.Messages = append(r.Messages, canon.Message{Role: m.Role, Blocks: bs})
	}
	for _, t := range w.Tools {
		if t.InputSchema == nil && t.Type != "" && t.Type != "custom" {
			continue // Anthropic server tools
		}
		r.Tools = append(r.Tools, canon.Tool{Name: t.Name, Description: t.Description, Schema: t.InputSchema, CacheControl: t.CacheControl})
	}
	if tc := w.ToolChoice; tc != nil {
		r.ToolChoice = &canon.ToolChoice{Type: tc.Type, Name: tc.Name}
		if tc.DisableParallelToolUse {
			f := false
			r.ParallelTools = &f
		}
	}
	if w.Thinking != nil && w.Thinking.Type != "disabled" {
		r.ThinkBudget = w.Thinking.BudgetTokens
		if w.Thinking.Type == "adaptive" {
			r.Effort = "high"
		}
	}
	if w.OutputConfig != nil && w.OutputConfig.Effort != "" {
		r.Effort = w.OutputConfig.Effort
	}
	return r, nil
}

var badID = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// SafeID makes a tool id acceptable to Anthropic, deterministically.
func SafeID(id string) string { return badID.ReplaceAllString(id, "_") }

func ptr(s string) *string { return &s }

func encodeBlocks(bs []canon.Block) []wireBlock {
	out := []wireBlock{}
	for _, b := range bs {
		w := wireBlock{Type: b.Type, CacheControl: b.CacheControl}
		switch b.Type {
		case canon.Text:
			if b.Text == "" {
				continue
			}
			w.Text = ptr(b.Text)
		case canon.Thinking:
			if b.Signature == "" {
				continue // unsigned thinking is rejected upstream
			}
			w.Thinking, w.Signature = ptr(b.Text), b.Signature
		case canon.RedactedThinking:
			w.Data = b.Signature
		case canon.Image:
			if b.Data != "" {
				w.Source = &wireSource{Type: "base64", MediaType: b.MediaType, Data: b.Data}
			} else {
				w.Source = &wireSource{Type: "url", URL: b.URL}
			}
		case canon.ToolUse:
			w.ID, w.Name, w.Input = SafeID(b.ID), b.Name, b.Input
			if len(w.Input) == 0 {
				w.Input = json.RawMessage("{}")
			}
		case canon.ToolResult:
			w.ToolUseID, w.IsError = SafeID(b.ToolUseID), b.IsError
			w.Content, _ = json.Marshal(encodeBlocks(b.Content))
		}
		out = append(out, w)
	}
	return out
}

// EncodeRequest renders the upstream Messages body.
func EncodeRequest(r *canon.Request) ([]byte, error) {
	w := wireReq{Model: r.Model, MaxTokens: r.MaxTokens, Temperature: r.Temperature, TopP: r.TopP, Stop: r.Stop, Stream: r.Stream}
	if w.MaxTokens <= 0 {
		w.MaxTokens = defaultMaxTokens
	}
	if len(r.System) > 0 {
		w.System, _ = json.Marshal(encodeBlocks(r.System))
	}
	budget := r.ThinkBudget
	if budget == 0 {
		budget = canon.BudgetFromEffort(r.Effort)
	}
	// Tool turns without a signed thinking block are invalid with thinking on.
	for _, m := range r.Messages {
		var tool, signed bool
		for _, b := range m.Blocks {
			tool = tool || b.Type == canon.ToolUse
			signed = signed || (b.Type == canon.Thinking && b.Signature != "") || b.Type == canon.RedactedThinking
		}
		if m.Role == "assistant" && tool && !signed {
			budget = 0
		}
	}
	// A forced tool choice is incompatible with thinking.
	if tc := r.ToolChoice; tc != nil && (tc.Type == "any" || tc.Type == "tool") {
		budget = 0
	}
	if budget > 0 {
		budget = max(budget, 1024)
		if w.MaxTokens <= budget {
			w.MaxTokens = budget + defaultMaxTokens
		}
		w.Thinking = &struct {
			Type         string `json:"type"`
			BudgetTokens int    `json:"budget_tokens,omitempty"`
		}{Type: "enabled", BudgetTokens: budget}
		w.Temperature, w.TopP = nil, nil
	}
	var last string
	var pending []canon.Block
	flush := func() {
		if bs := encodeBlocks(pending); len(bs) > 0 {
			c, _ := json.Marshal(bs)
			w.Messages = append(w.Messages, wireMsg{Role: last, Content: c})
		}
		pending = nil
	}
	for _, m := range r.Messages {
		if m.Role != last {
			flush()
			last = m.Role
		}
		pending = append(pending, m.Blocks...)
	}
	flush()
	for _, t := range r.Tools {
		s := t.Schema
		if len(s) == 0 {
			s = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		w.Tools = append(w.Tools, wireTool{Name: t.Name, Description: t.Description, InputSchema: s, CacheControl: t.CacheControl})
	}
	noPar := r.ParallelTools != nil && !*r.ParallelTools
	if (r.ToolChoice != nil || noPar) && len(w.Tools) > 0 {
		tc := canon.ToolChoice{Type: "auto"}
		if r.ToolChoice != nil {
			tc = *r.ToolChoice
		}
		w.ToolChoice = &struct {
			Type                   string `json:"type"`
			Name                   string `json:"name,omitempty"`
			DisableParallelToolUse bool   `json:"disable_parallel_tool_use,omitempty"`
		}{Type: tc.Type, Name: tc.Name, DisableParallelToolUse: noPar && tc.Type != "none"}
	}
	return json.Marshal(w)
}

// Estimate approximates input tokens (~4 bytes per token) for count_tokens
// when the upstream cannot count.
func Estimate(r *canon.Request) int {
	n := 0
	var walk func([]canon.Block)
	walk = func(bs []canon.Block) {
		for _, b := range bs {
			n += len(b.Text) + len(b.Input) + len(b.Name)
			if b.Type == canon.Image {
				n += 6400
			}
			walk(b.Content)
		}
	}
	walk(r.System)
	for _, m := range r.Messages {
		walk(m.Blocks)
		n += 16
	}
	for _, t := range r.Tools {
		n += len(t.Name) + len(t.Description) + len(t.Schema)
	}
	return n/4 + 1
}
