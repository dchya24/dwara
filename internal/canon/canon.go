// Package canon is the internal request/response/stream model every wire
// format decodes into and encodes from, so no format has to pivot through another.
package canon

import "encoding/json"

const (
	Text             = "text"
	Image            = "image"
	Thinking         = "thinking"
	RedactedThinking = "redacted_thinking"
	ToolUse          = "tool_use"
	ToolResult       = "tool_result"
)

const (
	StopEnd      = "end_turn"
	StopMax      = "max_tokens"
	StopTool     = "tool_use"
	StopSequence = "stop_sequence"
	StopRefusal  = "refusal"
)

type Block struct {
	Type string
	Text string // text, thinking

	MediaType, Data, URL string // image (base64 Data or URL)

	ID, Name string          // tool_use
	Input    json.RawMessage // tool_use arguments (JSON object)
	Custom   bool            // tool_use of a freeform (non-JSON) tool

	ToolUseID string // tool_result
	Content   []Block
	IsError   bool

	Signature    string // thinking signature / redacted data
	CacheControl json.RawMessage
}

type Message struct {
	Role   string // user | assistant
	Blocks []Block
}

type Tool struct {
	Name, Description string
	Schema            json.RawMessage
	Custom            bool
	CacheControl      json.RawMessage
}

type ToolChoice struct {
	Type string // auto | any | none | tool
	Name string
}

type Request struct {
	Model         string
	System        []Block
	Messages      []Message
	Tools         []Tool
	ToolChoice    *ToolChoice
	ParallelTools *bool
	MaxTokens     int
	Temperature   *float64
	TopP          *float64
	Stop          []string
	Stream        bool
	ThinkBudget   int    // Anthropic-style budget; 0 = unset
	Effort        string // OpenAI-style effort; "" = unset
	User          string
}

type Usage struct {
	Input      int // excludes cached tokens
	Output     int // includes reasoning
	CacheRead  int
	CacheWrite int
	Reasoning  int
}

type Response struct {
	ID, Model  string
	Blocks     []Block
	StopReason string
	Usage      Usage
}

// Stream event types. Order: Start, (BlockStart, delta*, BlockStop)*, Stop | Error.
const (
	EvStart      = "start"
	EvBlockStart = "block_start"
	EvText       = "text"
	EvThinking   = "thinking"
	EvSignature  = "signature"
	EvArgs       = "args"
	EvBlockStop  = "block_stop"
	EvStop       = "stop"
	EvError      = "error"
	EvPing       = "ping"
)

type Event struct {
	Type       string
	Index      int
	Block      Block  // BlockStart
	Text       string // deltas, error message
	ID, Model  string // Start
	StopReason string // Stop
	Usage      Usage  // Start (input side), Stop (final)
}

// EffortFromBudget and BudgetFromEffort map between the two thinking styles.
func EffortFromBudget(n int) string {
	switch {
	case n <= 0:
		return ""
	case n <= 4096:
		return "low"
	case n <= 16384:
		return "medium"
	}
	return "high"
}

func BudgetFromEffort(e string) int {
	switch e {
	case "minimal":
		return 1024
	case "low":
		return 4096
	case "medium":
		return 8192
	case "high", "xhigh", "max":
		return 16384
	}
	return 0
}

// Accumulator folds a stream into a Response (used to build final payloads).
type Accumulator struct {
	R    Response
	idx  map[int]int
	args map[int][]byte
}

func (a *Accumulator) Add(e Event) {
	if a.idx == nil {
		a.idx, a.args = map[int]int{}, map[int][]byte{}
	}
	at := func() *Block {
		i, ok := a.idx[e.Index]
		if !ok {
			return nil
		}
		return &a.R.Blocks[i]
	}
	switch e.Type {
	case EvStart:
		a.R.ID, a.R.Model, a.R.Usage = e.ID, e.Model, e.Usage
	case EvBlockStart:
		a.idx[e.Index] = len(a.R.Blocks)
		a.R.Blocks = append(a.R.Blocks, e.Block)
	case EvText, EvThinking:
		if b := at(); b != nil {
			b.Text += e.Text
		}
	case EvSignature:
		if b := at(); b != nil {
			b.Signature += e.Text
		}
	case EvArgs:
		a.args[e.Index] = append(a.args[e.Index], e.Text...)
	case EvBlockStop:
		if b := at(); b != nil && b.Type == ToolUse {
			b.Input = ArgsJSON(a.args[e.Index])
		}
	case EvStop:
		a.R.StopReason, a.R.Usage = e.StopReason, e.Usage
	}
}

// ArgsJSON turns accumulated tool arguments into valid JSON.
func ArgsJSON(b []byte) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage("{}")
	}
	if json.Valid(b) {
		return json.RawMessage(b)
	}
	q, _ := json.Marshal(string(b))
	return q
}
