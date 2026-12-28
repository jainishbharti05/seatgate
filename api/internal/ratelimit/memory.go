package ratelimit

import (
	"maps"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const cleanupInterval = time.Minute

// memory keeps the limits of one process, for as long as Redis is away. Its zero
// value is ready to use.
type memory struct {
	mu        sync.Mutex // guards the fields below
	people    map[string]*rate.Limiter
	cleanedAt time.Time
}

func (m *memory) take(now time.Time, key string, limit Limit) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	if now.Sub(m.cleanedAt) >= cleanupInterval {
		// Someone with their full burst is the same as someone new.
		maps.DeleteFunc(m.people, func(_ string, l *rate.Limiter) bool {
			return l.TokensAt(now) >= float64(l.Burst())
		})
		m.cleanedAt = now
	}
	l, ok := m.people[key]
	if !ok {
		if m.people == nil {
			m.people = map[string]*rate.Limiter{}
		}
		l = rate.NewLimiter(rate.Every(limit.interval()), limit.Burst)
		m.people[key] = l
	}
	// A reservation says how long the wait is. Canceling it gives the place back.
	reservation := l.ReserveN(now, 1)
	wait := reservation.DelayFrom(now)
	if wait > 0 {
		reservation.CancelAt(now)
	}
	return wait
}
