package identity

import (
	"sync"
	"time"
)

// verifyLimiter adds an in-process burst guard on top of the database-backed
// per-account throttle for verification emails.
type verifyLimiter struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func newVerifyLimiter() *verifyLimiter {
	return &verifyLimiter{last: make(map[string]time.Time)}
}

func (l *verifyLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.last) > 10000 {
		cutoff := now.Add(-10 * time.Minute)
		for k, t := range l.last {
			if t.Before(cutoff) {
				delete(l.last, k)
			}
		}
	}
	if prev, ok := l.last[key]; ok && now.Sub(prev) < MinVerifyInterval {
		return false
	}
	l.last[key] = now
	return true
}
