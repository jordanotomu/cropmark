package web

import (
	"math"
	"sync"
	"time"
)

// limiter is a token bucket per key. It lives in memory, so every running
// copy of the server counts on its own; docs/ARCHITECTURE.md says what that
// means on a serverless host.
type limiter struct {
	burst float64       // requests allowed at once
	every time.Duration // time to earn one more
	keys  int           // most keys remembered
	now   func() time.Time

	mu      sync.Mutex
	buckets map[string]*bucket
}

type bucket struct {
	tokens float64
	seen   time.Time
}

func newLimiter(burst int, every time.Duration) *limiter {
	return &limiter{burst: float64(burst), every: every, keys: 10_000, now: time.Now, buckets: map[string]*bucket{}}
}

// take spends one token for key. When there is none it returns how long to
// wait for the next.
func (l *limiter) take(key string) (wait time.Duration, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.buckets[key]
	if b == nil {
		if len(l.buckets) >= l.keys {
			l.prune(now)
		}
		b = &bucket{tokens: l.burst, seen: now}
		l.buckets[key] = b
	}
	b.tokens = math.Min(l.burst, b.tokens+float64(now.Sub(b.seen))/float64(l.every))
	b.seen = now
	if b.tokens < 1 {
		return time.Duration((1 - b.tokens) * float64(l.every)), false
	}
	b.tokens--
	return 0, true
}

// prune forgets keys that have earned everything back. If a flood of new keys
// leaves none of those, it forgets the longest idle one instead of growing.
func (l *limiter) prune(now time.Time) {
	full := time.Duration(l.burst) * l.every
	oldest, at := "", now
	for k, b := range l.buckets {
		if now.Sub(b.seen) >= full {
			delete(l.buckets, k)
		} else if !b.seen.After(at) {
			oldest, at = k, b.seen
		}
	}
	if len(l.buckets) >= l.keys {
		delete(l.buckets, oldest)
	}
}
