// Package obs holds logging and (later) metrics helpers.
package obs

import (
	"io"
	"log/slog"
	"os"
	"strings"
)

var sensitive = map[string]bool{"authorization": true, "x-api-key": true, "cookie": true, "api_key": true, "secret": true, "token": true, "password": true}

// NewLogger writes redacted JSON logs to stderr and any extra sinks.
func NewLogger(level string, extra ...io.Writer) *slog.Logger {
	var l slog.Level
	switch strings.ToLower(level) {
	case "debug":
		l = slog.LevelDebug
	case "warn":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}
	out := io.MultiWriter(append([]io.Writer{os.Stderr}, extra...)...)
	return slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: l, ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if sensitive[strings.ToLower(a.Key)] {
			a.Value = slog.StringValue("[redacted]")
		}
		return a
	}}))
}
