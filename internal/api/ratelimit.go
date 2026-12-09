package api

import (
	"sync"
	"time"
)

// rateEntry records one allowed request and how much of the window it costs.
// Requests cost one unit; token budgets cost the estimated token count.
type rateEntry struct {
	at     time.Time
	weight int
}

type RateLimiter struct {
	mu          sync.Mutex
	buckets     map[string][]rateEntry
	lastCleanup time.Time
}

func NewRateLimiter() *RateLimiter {
	return &RateLimiter{buckets: make(map[string][]rateEntry), lastCleanup: time.Now()}
}

func (r *RateLimiter) Allow(key string, limit int, window time.Duration) bool {
	return r.AllowTokens(key, limit, 1, window)
}

// AllowTokens admits a request when the window still has room for its weight.
// A limit below one means unlimited. Weight below one counts as one so a single
// tiny request can never spin for free.
func (r *RateLimiter) AllowTokens(key string, limit, weight int, window time.Duration) bool {
	if limit <= 0 {
		return true
	}
	if weight < 1 {
		weight = 1
	}
	now := time.Now()
	cutoff := now.Add(-window)
	r.mu.Lock()
	defer r.mu.Unlock()
	entries := r.buckets[key]
	kept := entries[:0]
	used := 0
	for _, entry := range entries {
		if entry.at.After(cutoff) {
			kept = append(kept, entry)
			used += entry.weight
		}
	}
	if used+weight > limit {
		r.buckets[key] = kept
		return false
	}
	r.buckets[key] = append(kept, rateEntry{at: now, weight: weight})
	if now.Sub(r.lastCleanup) > 10*time.Minute {
		r.cleanup(cutoff)
		r.lastCleanup = now
	}
	return true
}

func (r *RateLimiter) cleanup(cutoff time.Time) {
	for key, entries := range r.buckets {
		kept := entries[:0]
		for _, entry := range entries {
			if entry.at.After(cutoff) {
				kept = append(kept, entry)
			}
		}
		if len(kept) == 0 {
			delete(r.buckets, key)
			continue
		}
		r.buckets[key] = kept
	}
}

func (r *RateLimiter) Reset(key string) {
	r.mu.Lock()
	delete(r.buckets, key)
	r.mu.Unlock()
}
