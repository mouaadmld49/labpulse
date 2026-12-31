package platform

import (
	"sync"
	"time"
)

// Limiter counts events per key in a sliding window. It lives in memory: there
// is a single server, and a restart may forget past attempts.
type Limiter struct {
	clock  Clock
	max    int
	window time.Duration

	mu     sync.Mutex
	events map[string][]time.Time
	sweep  time.Time
}

// NewLimiter allows max events per key during window.
func NewLimiter(clock Clock, maxEvents int, window time.Duration) *Limiter {
	return &Limiter{clock: clock, max: maxEvents, window: window, events: map[string][]time.Time{}}
}

// Take records an event and returns true, or returns false when key is over the
// limit. Checking and recording together stops parallel requests from getting through.
func (l *Limiter) Take(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock.Now()
	if now.Sub(l.sweep) >= l.window {
		for k := range l.events {
			l.prune(k, now)
		}
		l.sweep = now
	}
	l.prune(key, now)
	if len(l.events[key]) >= l.max {
		return false
	}
	l.events[key] = append(l.events[key], now)
	return true
}

// Reset forgets key, after a success.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.events, key)
}

func (l *Limiter) prune(key string, now time.Time) {
	events := l.events[key]
	i := 0
	for i < len(events) && now.Sub(events[i]) >= l.window {
		i++
	}
	if i == len(events) {
		delete(l.events, key)
		return
	}
	l.events[key] = events[i:]
}
