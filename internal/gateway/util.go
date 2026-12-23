package gateway

import (
	"encoding/json"
	"io"
	"time"
)

const (
	upstreamIdle = 5 * time.Minute
	bodyTimeout  = 2 * time.Minute
)

// idleBody closes a stream that stops producing data.
type idleBody struct {
	io.ReadCloser
	t *time.Timer
	d time.Duration
}

func idleGuard(rc io.ReadCloser, d time.Duration) io.ReadCloser {
	return &idleBody{ReadCloser: rc, d: d, t: time.AfterFunc(d, func() { rc.Close() })}
}

func (b *idleBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.t.Reset(b.d)
	return n, err
}

func (b *idleBody) Close() error {
	b.t.Stop()
	return b.ReadCloser.Close()
}

// Unwrap lets a backend recover its own body type.
func (b *idleBody) Unwrap() io.Reader { return b.ReadCloser }

func upstreamMessage(b []byte, fallback string) string {
	var v struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(b, &v) == nil {
		var obj struct{ Message string }
		var s string
		switch {
		case json.Unmarshal(v.Error, &obj) == nil && obj.Message != "":
			return obj.Message
		case json.Unmarshal(v.Error, &s) == nil && s != "":
			return s
		case v.Message != "":
			return v.Message
		}
	}
	if len(b) > 0 && len(b) < 500 {
		return string(b)
	}
	return fallback
}
