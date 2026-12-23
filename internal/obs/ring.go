package obs

import (
	"strings"
	"sync"
)

// Ring keeps the latest log lines and fans new ones out to subscribers.
type Ring struct {
	mu    sync.Mutex
	lines []string
	size  int
	subs  map[chan string]struct{}
}

func NewRing(size int) *Ring { return &Ring{size: size, subs: map[chan string]struct{}{}} }

func (r *Ring) Write(p []byte) (int, error) {
	line := strings.TrimRight(string(p), "\n")
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, line)
	if len(r.lines) > r.size {
		r.lines = append(r.lines[:0], r.lines[len(r.lines)-r.size:]...)
	}
	for c := range r.subs {
		select {
		case c <- line:
		default: // slow reader: skip
		}
	}
	return len(p), nil
}

// Subscribe returns the backlog, a live channel and its cancel function.
func (r *Ring) Subscribe() ([]string, <-chan string, func()) {
	c := make(chan string, 64)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.subs[c] = struct{}{}
	return append([]string(nil), r.lines...), c, func() {
		r.mu.Lock()
		delete(r.subs, c)
		r.mu.Unlock()
	}
}
