// Package usage records requests asynchronously, prices them and enforces
// retention.
package usage

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dchya24/ai-gateway/internal/gateway"
	"github.com/dchya24/ai-gateway/internal/store"
)

const (
	queueSize  = 512
	batchSize  = 100
	flushEvery = time.Second
	bodyCap    = 1 << 20
	// maxQueuedBodies bounds the memory held by recorded bodies.
	maxQueuedBodies = 16 << 20
)

// Retention is stored under the "retention" setting.
type Retention struct {
	DetailDays int `json:"detail_days"`
	EventDays  int `json:"event_days"`
}

var DefaultRetention = Retention{DetailDays: 7, EventDays: 90}

type Recorder struct {
	st   store.Repository
	log  *slog.Logger
	ch   chan gateway.Record
	done chan struct{}
	once sync.Once
	mu   sync.RWMutex
	shut bool
	held atomic.Int64 // body bytes currently queued or batched
}

func New(st store.Repository, log *slog.Logger) *Recorder {
	r := &Recorder{st: st, log: log, ch: make(chan gateway.Record, queueSize), done: make(chan struct{})}
	go r.run()
	return r
}

// Record never blocks the request path; it drops when the writer is far behind.
func (r *Recorder) Record(rec gateway.Record) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.shut {
		return
	}
	n := int64(len(rec.ReqBody) + len(rec.RespBody))
	if n > 0 && r.held.Add(n) > maxQueuedBodies {
		// Keep the accounting, drop the bodies.
		r.held.Add(-n)
		rec.ReqBody, rec.RespBody, n = nil, nil, 0
	}
	select {
	case r.ch <- rec:
	default:
		r.held.Add(-n)
		r.log.Warn("usage queue full, dropping record")
	}
}

// Close flushes queued records.
func (r *Recorder) Close() {
	r.once.Do(func() {
		r.mu.Lock()
		r.shut = true
		close(r.ch)
		r.mu.Unlock()
		<-r.done
	})
}

// Cost prices a request in micro-units.
func Cost(p store.Price, in, out, cacheRead, cacheWrite int) int64 {
	return (int64(in)*p.In + int64(out)*p.Out + int64(cacheRead)*p.CacheRead + int64(cacheWrite)*p.CacheWrite) / 1_000_000
}

func lookup(prices []store.Price, model string) store.Price {
	_, bare, _ := strings.Cut(model, "/")
	var fallback store.Price
	for _, p := range prices {
		if p.Model == model {
			return p
		}
		if p.Model == bare {
			fallback = p
		}
	}
	return fallback
}

func compress(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	w.Write(b[:min(len(b), bodyCap)])
	w.Close()
	return out.Bytes()
}

// Decompress restores a stored body.
func Decompress(b []byte) (string, error) {
	if len(b) == 0 {
		return "", nil
	}
	rd, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	out, err := io.ReadAll(io.LimitReader(rd, bodyCap))
	return string(out), err
}

func (r *Recorder) write(batch []gateway.Record) {
	defer func() {
		for _, x := range batch {
			r.held.Add(-int64(len(x.ReqBody) + len(x.RespBody)))
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	prices, err := r.st.ListPrices(ctx)
	if err != nil {
		r.log.Error("load pricing", "err", err)
	}
	events := make([]store.UsageEvent, 0, len(batch))
	for _, x := range batch {
		events = append(events, store.UsageEvent{Time: store.FmtTime(x.Time), KeyID: x.KeyID, UserID: x.UserID, ProviderID: x.ProviderID,
			ConnID: x.ConnID, Model: x.Model, Endpoint: x.Endpoint, Format: x.ClientFormat, Status: x.Status,
			LatencyMS: x.Latency.Milliseconds(), TTFBMS: x.TTFB.Milliseconds(), In: x.In, Out: x.Out, CacheRead: x.CacheRead,
			CacheWrite: x.CacheWrite, Reasoning: x.Reasoning, Error: x.Error,
			Cost:    Cost(lookup(prices, x.Model), x.In, x.Out, x.CacheRead, x.CacheWrite),
			ReqBody: compress(x.ReqBody), RespBody: compress(x.RespBody)})
	}
	if err := r.st.InsertUsage(ctx, events); err != nil {
		r.log.Error("write usage", "err", err, "lost", len(events))
	}
}

func (r *Recorder) run() {
	defer close(r.done)
	tick := time.NewTicker(flushEvery)
	defer tick.Stop()
	var batch []gateway.Record
	flush := func() {
		if len(batch) > 0 {
			r.write(batch)
			batch = nil
		}
	}
	for {
		select {
		case x, ok := <-r.ch:
			if !ok {
				flush()
				return
			}
			if batch = append(batch, x); len(batch) >= batchSize {
				flush()
			}
		case <-tick.C:
			flush()
		}
	}
}

// Prune applies the configured retention once.
func Prune(ctx context.Context, st store.Repository) error {
	ret := DefaultRetention
	if v, err := st.Setting(ctx, "retention"); err == nil {
		_ = json.Unmarshal([]byte(v), &ret)
	}
	if ret.DetailDays <= 0 {
		ret.DetailDays = DefaultRetention.DetailDays
	}
	if ret.EventDays <= 0 {
		ret.EventDays = DefaultRetention.EventDays
	}
	now := time.Now()
	return st.Prune(ctx, now.AddDate(0, 0, -ret.DetailDays), now.AddDate(0, 0, -ret.EventDays))
}

// RunRetention prunes hourly until ctx ends.
func (r *Recorder) RunRetention(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if err := Prune(ctx, r.st); err != nil && ctx.Err() == nil {
			r.log.Error("retention", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
