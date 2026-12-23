package gateway

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dchya24/ai-gateway/internal/auth"
	"github.com/dchya24/ai-gateway/internal/format/sse"
	"github.com/dchya24/ai-gateway/internal/store"
)

type clientFormat string

const (
	fmtOpenAI    clientFormat = "openai"
	fmtAnthropic clientFormat = "anthropic"
	fmtResponses clientFormat = "responses"
)

type call struct {
	format clientFormat
	key    store.APIKey
	body   []byte
}

func errorBody(f clientFormat, status int, msg string) any {
	typ := "api_error"
	switch status {
	case 400, 404, 413:
		typ = "invalid_request_error"
	case 401:
		typ = "authentication_error"
	case 403:
		typ = "permission_error"
	case 429:
		typ = "rate_limit_error"
	}
	if f == fmtAnthropic {
		return map[string]any{"type": "error", "error": map[string]any{"type": typ, "message": msg}}
	}
	return map[string]any{"error": map[string]any{"type": typ, "message": msg, "code": nil}}
}

func writeError(w http.ResponseWriter, f clientFormat, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	frame := sse.Frame("", errorBody(f, status, msg))
	w.Write(frame[len("data: "):])
}

// authed validates the API key and reads the (bounded) body.
func (s *Server) authed(f clientFormat, next func(http.ResponseWriter, *http.Request, *call)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := auth.ExtractKey(r)
		if key == "" {
			writeError(w, f, 401, "missing API key")
			return
		}
		k, err := s.Store.KeyByHash(r.Context(), auth.HashKey(s.Box, key))
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, f, 401, "invalid API key")
			return
		}
		if err != nil {
			s.Log.Error("key lookup", "err", err)
			writeError(w, f, 500, "internal error")
			return
		}
		if time.Since(k.LastUsedAt) > time.Minute {
			_ = s.Store.TouchKey(r.Context(), k.ID)
		}
		release, retry, ok := s.guard.enter(k.ID)
		if !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
			writeError(w, f, 429, "rate limit for this API key exceeded")
			return
		}
		defer release()
		c := &call{format: f, key: k}
		if r.Method == http.MethodPost {
			rc := http.NewResponseController(w)
			_ = rc.SetReadDeadline(time.Now().Add(bodyTimeout))
			c.body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, s.MaxBody))
			if err != nil {
				writeError(w, f, 413, "request body too large or unreadable")
				return
			}
		}
		_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
		next(w, r, c)
	}
}

func (c *call) allows(model string) bool {
	return Allowed(c.key.Models, model) && Allowed(c.key.Ceiling, model)
}

// Allowed reports whether model matches one of the patterns ("*" wildcards).
// An empty list allows everything.
func Allowed(patterns []string, model string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, p := range patterns {
		if match(p, model) {
			return true
		}
	}
	return false
}

func match(pattern, s string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == s
	}
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	for _, part := range parts[1 : len(parts)-1] {
		i := strings.Index(s, part)
		if i < 0 {
			return false
		}
		s = s[i+len(part):]
	}
	return strings.HasSuffix(s, parts[len(parts)-1])
}
