package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dchya24/ai-gateway/internal/canon"
	"github.com/dchya24/ai-gateway/internal/format/anthropic"
	"github.com/dchya24/ai-gateway/internal/format/openai"
	"github.com/dchya24/ai-gateway/internal/format/responses"
	"github.com/dchya24/ai-gateway/internal/provider"
	"github.com/dchya24/ai-gateway/internal/router"
	"github.com/dchya24/ai-gateway/internal/store"
)

const respCapture = 1 << 20

// Backend handles upstream kinds that are not plain HTTP + a wire format
// (Antigravity).
type Backend interface {
	Do(ctx context.Context, p store.Provider, c store.Connection, secret string, req *canon.Request) (*http.Response, error)
	DecodeStream(r io.Reader, emit func(canon.Event) error) error
}

type head struct {
	Model         string `json:"model"`
	Stream        bool   `json:"stream"`
	StreamOptions *struct {
		IncludeUsage bool `json:"include_usage"`
	} `json:"stream_options"`
}

// resolve parses the routing fields and applies the key's model policy.
func (s *Server) resolve(w http.ResponseWriter, r *http.Request, c *call) (head, []router.Target, bool) {
	var h head
	if err := json.Unmarshal(c.body, &h); err != nil || h.Model == "" {
		writeError(w, c.format, 400, "request body must be JSON with a model")
		return h, nil, false
	}
	name, _ := strings.CutSuffix(h.Model, "[1m]")
	if !c.allows(name) {
		writeError(w, c.format, 403, "this API key may not use model "+name)
		return h, nil, false
	}
	targets, err := s.Router.Resolve(r.Context(), name)
	if errors.Is(err, router.ErrUnknownModel) {
		writeError(w, c.format, 404, err.Error())
		return h, nil, false
	}
	if err != nil {
		s.Log.Error("resolve", "err", err)
		writeError(w, c.format, 500, "internal error")
		return h, nil, false
	}
	return h, targets, true
}

// withModel rewrites top-level fields while keeping every other field as sent.
func withModel(body []byte, model string, includeUsage bool) ([]byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, err
	}
	m["model"], _ = json.Marshal(model)
	if includeUsage {
		var so map[string]any
		_ = json.Unmarshal(m["stream_options"], &so)
		if so == nil {
			so = map[string]any{}
		}
		so["include_usage"] = true
		m["stream_options"], _ = json.Marshal(so)
	}
	return json.Marshal(m)
}

func renameField(body []byte, from, to string) ([]byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, err
	}
	if v, ok := m[from]; ok {
		m[to] = v
		delete(m, from)
	}
	return json.Marshal(m)
}

func decodeClient(f clientFormat, body []byte) (*canon.Request, error) {
	switch f {
	case fmtAnthropic:
		return anthropic.DecodeRequest(body)
	case fmtResponses:
		return responses.DecodeRequest(body)
	}
	return openai.DecodeRequest(body)
}

func passthrough(f clientFormat, kind string) bool {
	return (f == fmtOpenAI && kind == provider.KindOpenAI) || (f == fmtAnthropic && kind == provider.KindAnthropic)
}

func (s *Server) chat(w http.ResponseWriter, r *http.Request, c *call) {
	start := time.Now()
	h, targets, ok := s.resolve(w, r, c)
	if !ok {
		return
	}
	rec := Record{Time: start, KeyID: c.key.ID, UserID: c.key.UserID, Model: h.Model, Endpoint: r.URL.Path, ClientFormat: string(c.format)}
	if c.key.RecordDetails {
		// Copy a bounded prefix so queued records never pin large bodies.
		rec.ReqBody = bytes.Clone(c.body[:min(len(c.body), respCapture)])
	}
	defer func() {
		rec.Latency = time.Since(start)
		if s.Record != nil {
			s.Record(rec)
		}
	}()

	// Responses is always translated, so reject stateful requests up front.
	if c.format == fmtResponses {
		if _, err := responses.DecodeRequest(c.body); err != nil {
			rec.Status, rec.Error = 400, err.Error()
			writeError(w, c.format, 400, err.Error())
			return
		}
	}

	wantUsage := h.StreamOptions != nil && h.StreamOptions.IncludeUsage
	var decoded *canon.Request
	do := func(ctx context.Context, t router.Target, conn store.Connection, secret string) (*http.Response, error) {
		kind := t.Provider.Kind
		var body []byte
		var err error
		if passthrough(c.format, kind) {
			// Ask OpenAI-style upstreams for usage so it can be accounted.
			body, err = withModel(c.body, t.Model, kind == provider.KindOpenAI && h.Stream)
		} else {
			if decoded == nil {
				if decoded, err = decodeClient(c.format, c.body); err != nil {
					return nil, &clientError{err}
				}
			}
			req := *decoded
			req.Model = t.Model
			switch kind {
			case provider.KindOpenAI:
				body, err = openai.EncodeRequest(&req)
				// OpenAI's own reasoning models reject max_tokens; other
				// compatible servers often only know max_tokens.
				if err == nil && strings.Contains(t.Provider.BaseURL, "//api.openai.com") {
					body, err = renameField(body, "max_tokens", "max_completion_tokens")
				}
			case provider.KindAnthropic:
				body, err = anthropic.EncodeRequest(&req)
			default:
				b := s.Backends[kind]
				if b == nil {
					return nil, errors.New("unsupported provider kind " + kind)
				}
				resp, err := b.Do(ctx, t.Provider, conn, secret, &req)
				var ce interface{ ClientError() bool }
				if errors.As(err, &ce) {
					return nil, &clientError{err}
				}
				return resp, err
			}
		}
		if err != nil {
			return nil, &clientError{err}
		}
		extra := r.Header.Clone()
		if strings.HasSuffix(h.Model, "[1m]") && kind == provider.KindAnthropic {
			beta := "context-1m-2025-08-07"
			if v := extra.Get("anthropic-beta"); v != "" {
				beta = v + "," + beta
			}
			extra.Set("anthropic-beta", beta)
		}
		req, err := provider.NewRequest(ctx, t.Provider, secret, provider.OpChat, body, extra)
		if err != nil {
			return nil, err
		}
		return s.Client.Do(req)
	}

	got, fail := s.dispatch(r.Context(), targets, do)
	if fail != nil {
		rec.Status, rec.Error = fail.status, fail.msg
		if fail.retryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(fail.retryAfter.Seconds())+1))
		}
		writeError(w, c.format, fail.status, fail.msg)
		return
	}
	defer got.resp.Body.Close()
	rec.ProviderID, rec.ConnID, rec.Status = got.target.Provider.ID, got.conn.ID, 200
	rec.Model = got.target.Provider.Prefix + "/" + got.target.Model
	kind := got.target.Provider.Kind
	out := &client{w: w, start: start, rec: &rec, capture: c.key.RecordDetails}

	var usage canon.Usage
	var err error
	switch {
	case passthrough(c.format, kind):
		usage, err = s.relay(out, got.resp, kind, h.Stream, wantUsage)
	default:
		usage, err = s.translate(out, got.resp, c, decoded, kind, h, wantUsage)
	}
	rec.In, rec.Out, rec.CacheRead, rec.CacheWrite, rec.Reasoning = usage.Input, usage.Output, usage.CacheRead, usage.CacheWrite, usage.Reasoning
	if err != nil {
		rec.Error = err.Error()
		if r.Context().Err() != nil {
			rec.Status = 499
		} else {
			rec.Status = 502
			s.Log.Warn("response failed", "provider", got.target.Provider.Prefix, "err", err)
		}
	}
}

// client tracks what has been sent downstream.
type client struct {
	w       http.ResponseWriter
	start   time.Time
	rec     *Record
	wrote   bool
	capture bool
}

func (c *client) header(contentType string) {
	h := c.w.Header()
	h.Set("Content-Type", contentType)
	if strings.HasPrefix(contentType, "text/event-stream") {
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no")
	}
}

// send writes and flushes one chunk.
func (c *client) send(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	if !c.wrote {
		c.wrote = true
		c.rec.TTFB = time.Since(c.start)
	}
	if c.capture && len(c.rec.RespBody) < respCapture {
		c.rec.RespBody = append(c.rec.RespBody, b[:min(len(b), respCapture-len(c.rec.RespBody))]...)
	}
	if _, err := c.w.Write(b); err != nil {
		return err
	}
	_ = http.NewResponseController(c.w).Flush()
	return nil
}

// relay forwards a same-format response, only peeking at usage.
func (s *Server) relay(out *client, resp *http.Response, kind string, stream, wantUsage bool) (canon.Usage, error) {
	var u canon.Usage
	peek := func(b []byte) {
		if kind == provider.KindAnthropic {
			anthropic.ParseUsage(b, &u)
		} else if v, ok := openai.ParseUsage(b); ok {
			u = v
		}
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/json"
	}
	out.header(ct)
	if !stream || !strings.HasPrefix(ct, "text/event-stream") {
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			writeError(out.w, clientFormat(out.rec.ClientFormat), 502, "upstream read failed")
			return u, err
		}
		peek(b)
		return u, out.send(b)
	}
	br := bufio.NewReaderSize(resp.Body, 8<<10)
	var event []byte
	finished := false
	for {
		line, err := br.ReadBytes('\n')
		event = append(event, line...)
		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			data = bytes.TrimSpace(data)
			if bytes.Equal(data, []byte("[DONE]")) || bytes.Contains(data, []byte(`"message_stop"`)) {
				finished = true
			}
			if bytes.Contains(data, []byte(`"usage"`)) {
				peek(data)
				// Drop the usage-only chunk we asked for but the client did not.
				if kind == provider.KindOpenAI && !wantUsage && bytes.Contains(data, []byte(`"choices":[]`)) {
					event = event[:0]
					_, _ = br.ReadBytes('\n')
					continue
				}
			}
		}
		// Flush once per complete event.
		if len(bytes.TrimRight(line, "\r\n")) == 0 || err != nil || len(event) > 64<<10 {
			if werr := out.send(event); werr != nil {
				return u, werr
			}
			event = event[:0]
		}
		if err == io.EOF && finished {
			return u, nil
		}
		if err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			msg := "upstream stream was interrupted"
			if kind == provider.KindAnthropic {
				_ = out.send(append([]byte("\n\n"), anthropic.StreamEncoder{}.Encode(canon.Event{Type: canon.EvError, Text: msg})...))
			} else {
				_ = out.send(append([]byte("\n\n"), (&openai.StreamEncoder{}).Encode(canon.Event{Type: canon.EvError, Text: msg})...))
			}
			return u, err
		}
	}
}

type encoder interface{ Encode(canon.Event) []byte }

func customTools(r *canon.Request) map[string]bool {
	m := map[string]bool{}
	for _, t := range r.Tools {
		if t.Custom {
			m[t.Name] = true
		}
	}
	return m
}

func (s *Server) decodeStream(kind string, r io.Reader, emit func(canon.Event) error) error {
	switch kind {
	case provider.KindOpenAI:
		return openai.DecodeStream(r, emit)
	case provider.KindAnthropic:
		return anthropic.DecodeStream(r, emit)
	}
	return s.Backends[kind].DecodeStream(r, emit)
}

// translate converts the upstream response into the client's format.
func (s *Server) translate(out *client, resp *http.Response, c *call, req *canon.Request, kind string, h head, wantUsage bool) (canon.Usage, error) {
	var acc canon.Accumulator
	custom := customTools(req)
	if h.Stream {
		var enc encoder
		switch c.format {
		case fmtOpenAI:
			enc = &openai.StreamEncoder{IncludeUsage: wantUsage}
		case fmtAnthropic:
			enc = anthropic.StreamEncoder{}
		default:
			enc = &responses.Encoder{Custom: custom}
		}
		out.header("text/event-stream; charset=utf-8")
		started := false
		err := s.decodeStream(kind, resp.Body, func(e canon.Event) error {
			if e.Type == canon.EvStart {
				started = true
				if e.Model == "" {
					e.Model = h.Model
				}
				if e.ID == "" {
					e.ID = "gen" + strconv.FormatInt(time.Now().UnixNano(), 36)
				}
			}
			// Usage is all that is needed here; do not buffer content.
			if e.Type == canon.EvStart || e.Type == canon.EvStop {
				acc.Add(e)
			}
			return out.send(enc.Encode(e))
		})
		if err != nil {
			if !started {
				writeError(out.w, c.format, 502, "invalid upstream stream")
			} else {
				_ = out.send(enc.Encode(canon.Event{Type: canon.EvError, Text: "upstream stream failed: " + err.Error()}))
			}
		}
		return acc.R.Usage, err
	}

	var res *canon.Response
	var err error
	// Some backends only stream; fold their stream into one response.
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		err = s.decodeStream(kind, resp.Body, func(e canon.Event) error { acc.Add(e); return nil })
		res = &acc.R
	} else {
		var b []byte
		if b, err = io.ReadAll(resp.Body); err == nil {
			switch kind {
			case provider.KindAnthropic:
				res, err = anthropic.DecodeResponse(b)
			default:
				res, err = openai.DecodeResponse(b)
			}
		}
	}
	if err != nil {
		writeError(out.w, c.format, 502, "invalid upstream response")
		return canon.Usage{}, err
	}
	if res.Model == "" {
		res.Model = h.Model
	}
	var payload []byte
	switch c.format {
	case fmtOpenAI:
		payload = openai.EncodeResponse(res)
	case fmtAnthropic:
		payload = anthropic.EncodeResponse(res)
	default:
		payload = (&responses.Encoder{Custom: custom}).EncodeResponse(res)
	}
	out.header("application/json")
	return res.Usage, out.send(payload)
}
