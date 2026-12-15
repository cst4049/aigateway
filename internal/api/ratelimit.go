package api

import "org-portal/internal/service/common"

// RateLimiter is the in-process limiter used by the HTTP layer. The shared
// abstraction lives in common so the model-call path can enforce the same
// counters and a Redis implementation can replace it later.
type RateLimiter = common.MemoryLimiter

func NewRateLimiter() *RateLimiter {
	return common.NewMemoryLimiter()
}
