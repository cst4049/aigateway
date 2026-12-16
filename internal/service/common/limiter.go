package common

import (
	"sync"
	"time"
)

// RateCheck is one budget in a batch rate-limit decision. Limit below one
// means unlimited and the budget is neither checked nor counted. Weight below
// one counts as one so a single tiny request can never spin for free.
type RateCheck struct {
	Key    string
	Limit  int
	Weight int
}

// RateLimiter is the counter store shared by every traffic-control limit. The
// gateway starts with MemoryLimiter; a Redis-backed implementation can replace
// it later without changing call sites.
type RateLimiter interface {
	Allow(key string, limit int, window time.Duration) bool
	AllowTokens(key string, limit, weight int, window time.Duration) bool
	// AllowBatch checks every budget atomically and only counts the request
	// when all of them pass. It returns -1 when every check passes, otherwise
	// the index of the first check that exceeded its limit.
	AllowBatch(checks []RateCheck, window time.Duration) int
	// AddTokens records measured tokens against the given counters without
	// enforcing a limit. It is used after a call settles to charge the actual
	// completion tokens that pre-flight could only estimate.
	AddTokens(keys []string, weight int, window time.Duration)
	Reset(key string)
}

// rateEntry records one allowed request and how much of the window it costs.
// Requests cost one unit; token budgets cost the estimated token count.
type rateEntry struct {
	at     time.Time
	weight int
}

// MemoryLimiter is the in-process RateLimiter. Its state is per instance, so
// one instance must be shared by every component that enforces the same limit.
type MemoryLimiter struct {
	mu          sync.Mutex
	buckets     map[string][]rateEntry
	lastCleanup time.Time
}

func NewMemoryLimiter() *MemoryLimiter {
	return &MemoryLimiter{buckets: make(map[string][]rateEntry), lastCleanup: time.Now()}
}

func (r *MemoryLimiter) Allow(key string, limit int, window time.Duration) bool {
	return r.AllowTokens(key, limit, 1, window)
}

// AllowTokens admits a request when the window still has room for its weight.
// A limit below one means unlimited. Weight below one counts as one so a single
// tiny request can never spin for free.
func (r *MemoryLimiter) AllowTokens(key string, limit, weight int, window time.Duration) bool {
	return r.AllowBatch([]RateCheck{{Key: key, Limit: limit, Weight: weight}}, window) < 0
}

// AllowBatch evaluates every check against the same cutoff and commits all
// costs together. Nothing is counted when any check fails.
func (r *MemoryLimiter) AllowBatch(checks []RateCheck, window time.Duration) int {
	now := time.Now()
	cutoff := now.Add(-window)
	r.mu.Lock()
	defer r.mu.Unlock()

	keptByKey := make(map[string][]rateEntry)
	usedByKey := make(map[string]int)
	pending := make([]RateCheck, 0, len(checks))
	for i, check := range checks {
		if check.Limit <= 0 {
			continue
		}
		weight := check.Weight
		if weight < 1 {
			weight = 1
		}
		used, computed := usedByKey[check.Key]
		if !computed {
			entries := r.buckets[check.Key]
			kept := make([]rateEntry, 0, len(entries))
			for _, entry := range entries {
				if entry.at.After(cutoff) {
					kept = append(kept, entry)
					used += entry.weight
				}
			}
			keptByKey[check.Key] = kept
			usedByKey[check.Key] = used
		}
		if used+weight > check.Limit {
			return i
		}
		usedByKey[check.Key] = used + weight
		pending = append(pending, RateCheck{Key: check.Key, Limit: check.Limit, Weight: weight})
	}
	for key, entries := range keptByKey {
		r.buckets[key] = entries
	}
	for _, check := range pending {
		r.buckets[check.Key] = append(r.buckets[check.Key], rateEntry{at: now, weight: check.Weight})
	}
	if now.Sub(r.lastCleanup) > 10*time.Minute {
		r.cleanup(cutoff)
		r.lastCleanup = now
	}
	return -1
}

// AddTokens appends measured token usage to the current window of each
// counter. A non-positive weight is ignored because callers pass only the
// tokens that still need to be charged.
func (r *MemoryLimiter) AddTokens(keys []string, weight int, window time.Duration) {
	if weight < 1 || len(keys) == 0 {
		return
	}
	now := time.Now()
	cutoff := now.Add(-window)
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, key := range keys {
		r.buckets[key] = append(r.buckets[key], rateEntry{at: now, weight: weight})
	}
	if now.Sub(r.lastCleanup) > 10*time.Minute {
		r.cleanup(cutoff)
		r.lastCleanup = now
	}
}

func (r *MemoryLimiter) cleanup(cutoff time.Time) {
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

func (r *MemoryLimiter) Reset(key string) {
	r.mu.Lock()
	delete(r.buckets, key)
	r.mu.Unlock()
}
