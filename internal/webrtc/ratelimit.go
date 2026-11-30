package webrtc

import (
	"sync"
	"time"
)

// RateLimiter is a per-key sliding-window rate limiter.
// It allows at most limit events per window duration for each key.
type RateLimiter struct {
	mu      sync.Mutex
	windows map[string][]time.Time
	limit   int
	window  time.Duration
}

// NewRateLimiter returns a RateLimiter that allows limit events per window.
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		windows: make(map[string][]time.Time),
		limit:   limit,
		window:  window,
	}
}

// Allow reports whether key is within the rate limit.
// Expired timestamps are pruned on each call.
func (r *RateLimiter) Allow(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-r.window)

	// Prune expired entries in-place.
	ts := r.windows[key]
	valid := ts[:0]
	for _, t := range ts {
		if t.After(cutoff) {
			valid = append(valid, t)
		}
	}

	if len(valid) >= r.limit {
		r.windows[key] = valid
		return false
	}
	r.windows[key] = append(valid, now)
	return true
}
