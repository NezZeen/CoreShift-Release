package cryptsvc

import (
	"sync"
	"time"
)

// limiter is a token bucket per address, kept in memory only.
type limiter struct {
	mu      sync.Mutex
	perSec  float64
	burst   float64
	now     func() time.Time
	buckets map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

const limiterMaxEntries = 50000

func newLimiter(perMin, burst int, now func() time.Time) *limiter {
	return &limiter{perSec: float64(perMin) / 60, burst: float64(burst), now: now, buckets: map[string]*bucket{}}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.buckets) >= limiterMaxEntries {
		// Drop the buckets that are full again (as good as absent); if
		// there are still too many, start over.
		for k, b := range l.buckets {
			if b.tokens+now.Sub(b.last).Seconds()*l.perSec >= l.burst {
				delete(l.buckets, k)
			}
		}
		if len(l.buckets) >= limiterMaxEntries {
			l.buckets = map[string]*bucket{}
		}
	}
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	b.tokens += now.Sub(b.last).Seconds() * l.perSec
	if b.tokens > l.burst {
		b.tokens = l.burst
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
