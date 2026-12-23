// Package sse reads and writes Server-Sent Events.
package sse

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
)

const maxLine = 8 << 20

// Read calls fn for every event until EOF or fn returns an error.
func Read(r io.Reader, fn func(event, data string) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), maxLine)
	var event string
	var data []string
	flush := func() error {
		if len(data) == 0 {
			event = ""
			return nil
		}
		err := fn(event, strings.Join(data, "\n"))
		event, data = "", data[:0]
		return err
	}
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if err := flush(); err != nil {
				return err
			}
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(line[5:], " "))
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return flush()
}

// Frame renders one event; event may be empty. v is JSON-encoded unless it is a string.
func Frame(event string, v any) []byte {
	var data []byte
	if s, ok := v.(string); ok {
		data = []byte(s)
	} else {
		data, _ = json.Marshal(v)
	}
	out := make([]byte, 0, len(data)+len(event)+16)
	if event != "" {
		out = append(append(append(out, "event: "...), event...), '\n')
	}
	out = append(append(out, "data: "...), data...)
	return append(out, '\n', '\n')
}
