package gateway

import (
	"sync"
	"time"
)

// guard caps in-flight requests and requests per minute for each API key.
type guard struct {
	maxActive, perMinute int

	mu   sync.Mutex
	keys map[int64]*keyLoad
}

type keyLoad struct {
	active, count int
	window        time.Time
}

// enter reserves a slot. On success the caller must call release; otherwise
// retry says how long to wait.
func (g *guard) enter(key int64) (release func(), retry time.Duration, ok bool) {
	if g.maxActive == 0 && g.perMinute == 0 {
		return func() {}, 0, true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.keys == nil {
		g.keys = map[int64]*keyLoad{}
	}
	k := g.keys[key]
	if k == nil {
		k = &keyLoad{}
		g.keys[key] = k
	}
	now := time.Now()
	if now.Sub(k.window) >= time.Minute {
		k.window, k.count = now, 0
	}
	if g.perMinute > 0 && k.count >= g.perMinute {
		return nil, k.window.Add(time.Minute).Sub(now), false
	}
	if g.maxActive > 0 && k.active >= g.maxActive {
		return nil, time.Second, false
	}
	k.count++
	k.active++
	return func() {
		g.mu.Lock()
		k.active--
		g.mu.Unlock()
	}, 0, true
}
