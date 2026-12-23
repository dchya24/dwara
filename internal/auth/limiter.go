package auth

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Limiter blocks a subject after too many failures inside a window.
type Limiter struct {
	Max    int
	Window time.Duration

	mu sync.Mutex
	m  map[string]*bucket
}

type bucket struct {
	n     int
	reset time.Time
}

const maxSubjects = 10000

// Allow reports whether every subject is still under the limit, and counts the
// attempt up front so parallel guesses cannot slip through.
func (l *Limiter) Allow(subjects ...string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.m == nil {
		l.m = map[string]*bucket{}
	}
	if len(l.m) >= maxSubjects {
		l.evict(now)
	}
	for _, s := range subjects {
		b := l.m[s]
		if b == nil || !b.reset.After(now) {
			b = &bucket{reset: now.Add(l.Window)}
			l.m[s] = b
		}
		if b.n >= l.Max {
			// Stop here: a blocked address (listed first) must not be able to
			// create further buckets.
			return false
		}
		b.n++
	}
	return true
}

// evict drops expired buckets, then the least used ones, until there is room.
func (l *Limiter) evict(now time.Time) {
	for n := 0; n <= l.Max && len(l.m) >= maxSubjects*9/10; n++ {
		for k, b := range l.m {
			if !b.reset.After(now) || b.n <= n {
				delete(l.m, k)
			}
		}
	}
}

func (l *Limiter) Reset(subjects ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range subjects {
		delete(l.m, s)
	}
}

// Proxies is the set of peers allowed to speak for a client.
type Proxies []*net.IPNet

func ParseProxies(list []string) (Proxies, error) {
	var out Proxies
	for _, s := range list {
		if !strings.Contains(s, "/") {
			if strings.Contains(s, ":") {
				s += "/128"
			} else {
				s += "/32"
			}
		}
		_, n, err := net.ParseCIDR(s)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

func (p Proxies) trusts(ip net.IP) bool {
	for _, n := range p {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// FromProxy reports whether the direct peer is a trusted proxy.
func (p Proxies) FromProxy(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return ip != nil && p.trusts(ip)
}

// ClientIP walks X-Forwarded-For right to left, only past trusted hops.
func (p Proxies) ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if !p.FromProxy(r) {
		return host
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		ip := net.ParseIP(strings.TrimSpace(hops[i]))
		if ip == nil {
			break
		}
		host = ip.String()
		if !p.trusts(ip) {
			break
		}
	}
	return host
}
