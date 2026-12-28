package httpapi

import (
	"sync"
	"time"
)

// failLimiter blocks a client after too many failures inside a sliding window.
// Successful attempts cost nothing.
type failLimiter struct {
	window time.Duration
	max    int

	mu    sync.Mutex
	fails map[string][]time.Time
}

func newFailLimiter(window time.Duration, max int) *failLimiter {
	return &failLimiter{window: window, max: max, fails: map[string][]time.Time{}}
}

// allowed reports whether key may try again, forgetting failures that aged out.
func (l *failLimiter) allowed(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := time.Now().Add(-l.window)
	recent := l.fails[key]
	for len(recent) > 0 && !recent[0].After(cutoff) {
		recent = recent[1:]
	}
	if len(recent) == 0 {
		delete(l.fails, key)
		return true
	}
	l.fails[key] = recent
	return len(recent) < l.max
}

func (l *failLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fails[key] = append(l.fails[key], time.Now())
}

func (l *failLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, key)
}
