package auth

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// maxLimiterKeys bounds the memory of each limiter to a few MB.
const maxLimiterKeys = 10_000

// limiter allows `limit` attempts in a row for each key, and gives them back
// one by one, all of them in `window`. So whoever runs out of attempts waits
// only window/limit for the next one, not the whole window.
type limiter struct {
	limit    float64
	interval time.Duration // to give one attempt back
	maxKeys  int
	now      func() time.Time

	mu      sync.Mutex
	buckets map[string]*bucket
}

type bucket struct {
	attempts float64 // left
	updated  time.Time
}

func newLimiter(limit int, window time.Duration) *limiter {
	return &limiter{
		limit:    float64(limit),
		interval: window / time.Duration(limit),
		maxKeys:  maxLimiterKeys,
		now:      time.Now,
		buckets:  make(map[string]*bucket),
	}
}

// take uses one attempt. If there is none left, it returns how long to wait.
func (l *limiter) take(key string) (wait time.Duration, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	b := l.buckets[key]
	if b == nil {
		if len(l.buckets) >= l.maxKeys {
			l.makeRoom(now)
		}
		b = &bucket{attempts: l.limit}
		l.buckets[key] = b
	} else {
		b.attempts = l.attemptsAt(b, now)
	}
	b.updated = now

	if b.attempts < 1 {
		return time.Duration((1 - b.attempts) * float64(l.interval)), false
	}
	b.attempts--
	return 0, true
}

// giveBack undoes a take.
func (l *limiter) giveBack(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b := l.buckets[key]; b != nil {
		b.attempts = min(b.attempts+1, l.limit)
	}
}

func (l *limiter) attemptsAt(b *bucket, now time.Time) float64 {
	return min(b.attempts+float64(now.Sub(b.updated))/float64(l.interval), l.limit)
}

// makeRoom forgets the keys that have all their attempts, which changes
// nothing for them. If there are none, it forgets the least recently used one.
func (l *limiter) makeRoom(now time.Time) {
	oldest, oldestTime := "", now
	for key, b := range l.buckets {
		if l.attemptsAt(b, now) >= l.limit {
			delete(l.buckets, key)
		} else if oldest == "" || b.updated.Before(oldestTime) {
			oldest, oldestTime = key, b.updated
		}
	}
	if len(l.buckets) >= l.maxKeys {
		delete(l.buckets, oldest)
	}
}

// clientIp returns what identifies the client in the limits by IP.
//
// X-Forwarded-For is ignored without trustProxy, because anyone can send it.
// With it, only the last address counts: the proxy added that one, and the
// client can have sent the others.
func clientIp(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if values := r.Header.Values("X-Forwarded-For"); len(values) > 0 {
			last := values[len(values)-1]
			last = strings.TrimSpace(last[strings.LastIndex(last, ",")+1:])
			if ip, err := netip.ParseAddr(last); err == nil {
				return limiterKey(ip)
			}
		}
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	return limiterKey(ip)
}

// limiterKey groups the addresses of an IPv6 client, which usually has a whole
// /64 network.
func limiterKey(ip netip.Addr) string {
	ip = ip.Unmap().WithZone("")
	if ip.Is6() {
		if network, err := ip.Prefix(64); err == nil {
			return network.String()
		}
	}
	return ip.String()
}
