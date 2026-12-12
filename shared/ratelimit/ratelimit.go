// Package ratelimit limits how many requests each key may make in a window.
package ratelimit

import (
	"sync"
	"time"
)

// maxKeys bounds memory use when a caller keeps inventing new keys.
const maxKeys = 100_000

// Limiter is a sliding window limiter: a key is allowed at most limit requests
// in any window. It only knows about requests seen by this process.
type Limiter struct {
	limit  int
	window time.Duration
	now    func() time.Time

	mu        sync.Mutex
	hits      map[string][]time.Time // oldest first
	nextSweep time.Time
}

func New(limit int, window time.Duration) *Limiter {
	return &Limiter{limit: limit, window: window, now: time.Now, hits: map[string][]time.Time{}}
}

// Allow records a request for key if it is within the limit. If it is not,
// retryAfter says how long until the next one would be.
func (l *Limiter) Allow(key string) (ok bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	cutoff := now.Add(-l.window)
	if now.After(l.nextSweep) {
		l.sweep(cutoff)
		l.nextSweep = now.Add(l.window)
	}

	hits, known := l.hits[key]
	if !known && len(l.hits) >= maxKeys {
		return false, l.window
	}
	for len(hits) > 0 && !hits[0].After(cutoff) {
		hits = hits[1:]
	}
	// rejected requests are not recorded, so a blocked caller recovers
	if len(hits) >= l.limit {
		l.hits[key] = hits
		return false, hits[0].Sub(cutoff)
	}
	l.hits[key] = append(hits, now)
	return true, 0
}

// sweep forgets keys with no requests left in the window. l.mu must be held.
func (l *Limiter) sweep(cutoff time.Time) {
	for key, hits := range l.hits {
		if len(hits) == 0 || !hits[len(hits)-1].After(cutoff) {
			delete(l.hits, key)
		}
	}
}
