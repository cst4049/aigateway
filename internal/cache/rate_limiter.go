package cache

import (
	"context"
	"sync/atomic"
	"time"

	"org-portal/internal/service/common"

	"github.com/redis/go-redis/v9"
)

const (
	// rateLimitPrefix namespaces every Redis limiter key. Traffic-control keys
	// are ordered so a prefix scan can derive higher-level totals:
	//
	//	rpm:org:{orgID}
	//	rpm:org:{orgID}:user:{userID}
	//	rpm:org:{orgID}:user:{userID}:token:{tokenID}
	//	rpm:user:{userID}
	//	rpm:user:{userID}:token:{tokenID}
	//
	// The tpm family has the same layout. Like new-api's Redis fixed-window
	// limiter, the key carries the window period as its TTL: the first request
	// opens a full window and the key expires after that period. Keys created
	// later under an active parent inherit the parent's remaining TTL, so every
	// key in one hierarchy expires together and a prefix sum matches the parent
	// counter.
	rateLimitPrefix      = "org-portal:rate:"
	redisFailureCooldown = 5 * time.Second
)

// allowBatchScript checks every budget before incrementing any key. Each key
// is an integer counter whose TTL is the current window period. The script
// follows new-api's fixed-window behavior: the first request sets the full
// window TTL, later requests preserve it, and an existing key without a TTL is
// repaired instead of staying limited forever. A key created mid-window in a
// hierarchical batch gets the smallest active TTL in that batch so parent and
// child counters expire on the same boundary.
const allowBatchScript = `
local window = tonumber(ARGV[1])
local pending = {}
local windowTTL = 0
for i = 1, #KEYS do
  local limit = tonumber(ARGV[(i - 1) * 2 + 2])
  local weight = tonumber(ARGV[(i - 1) * 2 + 3])
  if limit > 0 then
    if weight < 1 then weight = 1 end
    local key = KEYS[i]
    local current = tonumber(redis.call('GET', key) or '0')
    local planned = pending[key] or 0
    if current + planned + weight > limit then
      return i
    end
    pending[key] = planned + weight
    local pttl = redis.call('PTTL', key)
    if pttl > 0 and (windowTTL == 0 or pttl < windowTTL) then
      windowTTL = pttl
    end
  end
end
if next(pending) == nil then
  return 0
end
if windowTTL <= 0 then
  windowTTL = window
end
for key, weight in pairs(pending) do
  redis.call('INCRBY', key, weight)
  if redis.call('PTTL', key) < 0 then
    redis.call('PEXPIRE', key, windowTTL)
  end
end
return 0
`

// addTokensScript records measured tokens without checking limits. Existing
// windows keep their remaining TTL so recorded usage expires with the window
// that admitted the request; a batch whose keys all expired opens a new window.
const addTokensScript = `
local window = tonumber(ARGV[1])
local weight = tonumber(ARGV[2])
if weight < 1 or #KEYS == 0 then
  return 0
end
local windowTTL = 0
for i = 1, #KEYS do
  local pttl = redis.call('PTTL', KEYS[i])
  if pttl > 0 and (windowTTL == 0 or pttl < windowTTL) then
    windowTTL = pttl
  end
end
if windowTTL <= 0 then
  windowTTL = window
end
for i = 1, #KEYS do
  redis.call('INCRBY', KEYS[i], weight)
  if redis.call('PTTL', KEYS[i]) < 0 then
    redis.call('PEXPIRE', KEYS[i], windowTTL)
  end
end
return 1
`

// RedisRateLimiter keeps shared rate-limit counters in Redis so every gateway
// instance enforces one set of budgets. Updates are atomic across all layers of
// a call. When Redis is unreachable it falls back to an in-process limiter and
// retries Redis after a short cooldown instead of paying the network timeout on
// every request.
type RedisRateLimiter struct {
	client    *redis.Client
	fallback  *common.MemoryLimiter
	downUntil atomic.Int64
}

// NewRedisRateLimiter creates a Redis-backed limiter. An empty or invalid
// address returns nil so callers keep using the in-memory limiter.
func NewRedisRateLimiter(addr string) *RedisRateLimiter {
	client := newRedisClient(addr)
	if client == nil {
		return nil
	}
	return &RedisRateLimiter{client: client, fallback: common.NewMemoryLimiter()}
}

func (r *RedisRateLimiter) Allow(key string, limit int, window time.Duration) bool {
	return r.AllowTokens(key, limit, 1, window)
}

func (r *RedisRateLimiter) AllowTokens(key string, limit, weight int, window time.Duration) bool {
	return r.AllowBatch([]common.RateCheck{{Key: key, Limit: limit, Weight: weight}}, window) < 0
}

// AllowBatch checks every budget atomically. A failed batch counts nothing, so
// parent and key counters always stay equal to the sum of their children.
func (r *RedisRateLimiter) AllowBatch(checks []common.RateCheck, window time.Duration) int {
	if len(checks) == 0 {
		return -1
	}
	if window <= 0 {
		return r.fallback.AllowBatch(checks, window)
	}
	if until := r.downUntil.Load(); until > time.Now().UnixNano() {
		return r.fallback.AllowBatch(checks, window)
	}
	keys := make([]string, len(checks))
	args := make([]any, 0, 1+len(checks)*2)
	args = append(args, window.Milliseconds())
	for i, check := range checks {
		keys[i] = rateLimitPrefix + check.Key
		args = append(args, check.Limit, check.Weight)
	}
	result, err := r.client.Eval(context.Background(), allowBatchScript, keys, args...).Int64()
	if err != nil {
		r.markDown()
		return r.fallback.AllowBatch(checks, window)
	}
	r.markUp()
	if result > 0 {
		return int(result - 1)
	}
	return -1
}

func (r *RedisRateLimiter) AddTokens(keys []string, weight int, window time.Duration) {
	if len(keys) == 0 || weight < 1 {
		return
	}
	if window <= 0 {
		r.fallback.AddTokens(keys, weight, window)
		return
	}
	if until := r.downUntil.Load(); until > time.Now().UnixNano() {
		r.fallback.AddTokens(keys, weight, window)
		return
	}
	redisKeys := make([]string, len(keys))
	for i, key := range keys {
		redisKeys[i] = rateLimitPrefix + key
	}
	err := r.client.Eval(context.Background(), addTokensScript, redisKeys, window.Milliseconds(), weight).Err()
	if err != nil {
		r.markDown()
		r.fallback.AddTokens(keys, weight, window)
		return
	}
	r.markUp()
}

func (r *RedisRateLimiter) Reset(key string) {
	r.fallback.Reset(key)
	if until := r.downUntil.Load(); until > time.Now().UnixNano() {
		return
	}
	if err := r.client.Del(context.Background(), rateLimitPrefix+key).Err(); err != nil {
		r.markDown()
		return
	}
	r.markUp()
}

func (r *RedisRateLimiter) markDown() {
	r.downUntil.Store(time.Now().Add(redisFailureCooldown).UnixNano())
}

func (r *RedisRateLimiter) markUp() {
	if r.downUntil.Load() != 0 {
		r.downUntil.Store(0)
	}
}
