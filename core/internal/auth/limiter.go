package auth

import (
	"encoding/json"
	"sync"
	"time"
)

// Limiter implements a fixed-window login throttle with temporary lockouts.
// It bounds its key space to avoid memory exhaustion from distributed attacks.
type Limiter struct {
	mu         sync.Mutex
	entries    map[string]*limiterEntry
	maxFails   int
	window     time.Duration
	blockFor   time.Duration
	maxEntries int
	now        func() time.Time
}

type limiterEntry struct {
	fails        int
	windowStart  time.Time
	blockedUntil time.Time
	lastSeen     time.Time
}

// NewLimiter creates a limiter allowing maxFails failures per window.
func NewLimiter(maxFails int, window, blockFor time.Duration) *Limiter {
	if maxFails < 1 {
		maxFails = 5
	}
	if window <= 0 {
		window = 15 * time.Minute
	}
	if blockFor <= 0 {
		blockFor = 15 * time.Minute
	}
	return &Limiter{
		entries:    map[string]*limiterEntry{},
		maxFails:   maxFails,
		window:     window,
		blockFor:   blockFor,
		maxEntries: 20000,
		now:        func() time.Time { return time.Now().UTC() },
	}
}

// Allow reports whether the key may attempt authentication. If not, the
// returned duration is a retry hint.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	e, ok := l.entries[key]
	if !ok {
		return true, 0
	}
	if now.Before(e.blockedUntil) {
		return false, e.blockedUntil.Sub(now)
	}
	if now.Sub(e.windowStart) > l.window {
		e.fails = 0
		e.windowStart = now
	}
	return true, 0
}

// Fail records one failed attempt.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	e, ok := l.entries[key]
	if !ok {
		if len(l.entries) >= l.maxEntries {
			l.evictLocked()
		}
		e = &limiterEntry{windowStart: now}
		l.entries[key] = e
	}
	e.lastSeen = now
	if now.Sub(e.windowStart) > l.window {
		e.windowStart = now
		e.fails = 0
	}
	e.fails++
	if e.fails >= l.maxFails {
		e.blockedUntil = now.Add(l.blockFor)
		e.fails = 0
		e.windowStart = now
	}
}

// Success clears failure state for a key.
func (l *Limiter) Success(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// Cleanup removes stale entries.
func (l *Limiter) Cleanup() {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := l.now().Add(-l.window - l.blockFor)
	for k, e := range l.entries {
		if e.lastSeen.Before(cutoff) && e.blockedUntil.Before(l.now()) {
			delete(l.entries, k)
		}
	}
}

func (l *Limiter) evictLocked() {
	var oldestKey string
	var oldest time.Time
	for k, e := range l.entries {
		if oldestKey == "" || e.lastSeen.Before(oldest) {
			oldestKey, oldest = k, e.lastSeen
		}
	}
	if oldestKey != "" {
		delete(l.entries, oldestKey)
	}
}

func jsonUnmarshal(raw []byte, dst any) error { return json.Unmarshal(raw, dst) }
