package api

import "org-portal/internal/service/common"

// RateLimiter is the in-process limiter used by the HTTP layer and tests. The
// shared abstraction lives in common so the model-call path and HTTP handlers
// enforce the same counters; production wires the Redis implementation through
// cache.NewRedisRateLimiter when a Redis address is configured.
type RateLimiter = common.MemoryLimiter

func NewRateLimiter() *RateLimiter {
	return common.NewMemoryLimiter()
}
