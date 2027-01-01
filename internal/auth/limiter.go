package auth

import (
	"sync"
	"time"
)

// maxLimited bounds the memory of a Limiter.
const maxLimited = 100_000

// Limiter allows a number of wrong attempts for each key in a period of time.
// It lives in memory: a restart forgets it, and each server counts for itself.
type Limiter struct {
	max    int
	period time.Duration
	now    func() time.Time

	mu       sync.Mutex
	attempts map[string]attempts
}

type attempts struct {
	count int
	until time.Time
}

// NewLimiter allows max wrong attempts in each period, which starts at the
// first of them.
func NewLimiter(max int, period time.Duration) *Limiter {
	return &Limiter{max: max, period: period, now: time.Now, attempts: map[string]attempts{}}
}

// Take counts an attempt before its result is known, so that many at the same
// moment cannot slip past the limit. It returns zero, or how long to wait. Give
// the attempt back with Return when it turns out to be right.
func (l *Limiter) Take(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	a, known := l.attempts[key]
	if known && !now.Before(a.until) {
		a = attempts{}
	}
	if a.count >= l.max {
		return a.until.Sub(now)
	}
	if a.count == 0 {
		a.until = now.Add(l.period)
	}
	if !known && len(l.attempts) >= maxLimited {
		l.makeRoom(now)
	}
	a.count++
	l.attempts[key] = a
	return 0
}

// Return takes back an attempt that Take counted.
func (l *Limiter) Return(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, known := l.attempts[key]
	if !known {
		return
	}
	if a.count--; a.count <= 0 {
		delete(l.attempts, key)
		return
	}
	l.attempts[key] = a
}

// makeRoom forgets what has ended. If that is not enough it forgets a tenth of
// the rest, whichever they are: refusing everyone new instead would let an
// attacker with many addresses stop all sign-ins.
func (l *Limiter) makeRoom(now time.Time) {
	for key, a := range l.attempts {
		if !now.Before(a.until) {
			delete(l.attempts, key)
		}
	}
	for key := range l.attempts {
		if len(l.attempts) <= maxLimited*9/10 {
			return
		}
		delete(l.attempts, key)
	}
}
