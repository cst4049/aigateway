package cache

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"org-portal/internal/service/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func redisTestAddr(t *testing.T) string {
	t.Helper()
	addr := os.Getenv("ORG_PORTAL_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("set ORG_PORTAL_TEST_REDIS_ADDR to run Redis integration tests")
	}
	return addr
}

func TestRedisRateLimiterBatchIsAtomicAndHierarchical(t *testing.T) {
	addr := redisTestAddr(t)
	client := newRedisClient(addr)
	require.NotNil(t, client)
	limiter := NewRedisRateLimiter(addr)
	require.NotNil(t, limiter)

	suffix := fmt.Sprintf("%s:%d", t.Name(), time.Now().UnixNano())
	parent := "rpm:org:1:" + suffix
	tokenA := parent + ":user:2:token:10"
	tokenB := parent + ":user:2:token:11"
	keys := []string{rateLimitPrefix + parent, rateLimitPrefix + tokenA, rateLimitPrefix + tokenB}
	t.Cleanup(func() { _ = client.Del(context.Background(), keys...).Err() })

	// The token budget rejects the third call; the parent counter must not move.
	checks := []common.RateCheck{
		{Key: parent, Limit: 3, Weight: 1},
		{Key: tokenA, Limit: 2, Weight: 1},
	}
	require.Equal(t, -1, limiter.AllowBatch(checks, time.Minute))
	require.Equal(t, -1, limiter.AllowBatch(checks, time.Minute))
	assert.Equal(t, 1, limiter.AllowBatch(checks, time.Minute), "token A exceeded its limit")

	parentValue, err := client.Get(context.Background(), rateLimitPrefix+parent).Int()
	require.NoError(t, err)
	assert.Equal(t, 2, parentValue, "a rejected batch counts nothing")
	tokenAValue, err := client.Get(context.Background(), rateLimitPrefix+tokenA).Int()
	require.NoError(t, err)
	assert.Equal(t, 2, tokenAValue)

	// A second key under the same user fills the parent to its limit.
	secondChecks := []common.RateCheck{
		{Key: parent, Limit: 3, Weight: 1},
		{Key: tokenB, Limit: 5, Weight: 1},
	}
	require.Equal(t, -1, limiter.AllowBatch(secondChecks, time.Minute))
	parentValue, err = client.Get(context.Background(), rateLimitPrefix+parent).Int()
	require.NoError(t, err)
	assert.Equal(t, 3, parentValue)

	// The new token key inherits the active parent window TTL.
	parentTTL, err := client.PTTL(context.Background(), rateLimitPrefix+parent).Result()
	require.NoError(t, err)
	tokenBTTL, err := client.PTTL(context.Background(), rateLimitPrefix+tokenB).Result()
	require.NoError(t, err)
	assert.Greater(t, parentTTL, time.Duration(0))
	assert.LessOrEqual(t, parentTTL, time.Minute)
	assert.InDelta(t, float64(parentTTL), float64(tokenBTTL), float64(time.Second),
		"child window ends together with the parent window")

	// Prefix sums over the token keys equal the user total and parent counter.
	keysPattern := rateLimitPrefix + parent + ":user:2:token:*"
	matched, err := client.Keys(context.Background(), keysPattern).Result()
	require.NoError(t, err)
	total := 0
	for _, key := range matched {
		value, err := client.Get(context.Background(), key).Int()
		require.NoError(t, err)
		total += value
	}
	assert.Equal(t, 3, total, "token prefix sum matches the parent counter")

	limiter.Reset(parent)
	exists, err := client.Exists(context.Background(), rateLimitPrefix+parent).Result()
	require.NoError(t, err)
	assert.Zero(t, exists)
}

func TestRedisRateLimiterFullWindowTTL(t *testing.T) {
	addr := redisTestAddr(t)
	client := newRedisClient(addr)
	require.NotNil(t, client)
	limiter := NewRedisRateLimiter(addr)
	require.NotNil(t, limiter)

	suffix := fmt.Sprintf("%s:%d", t.Name(), time.Now().UnixNano())
	key := "rpm:user:1:" + suffix
	child := key + ":token:1"
	repair := "rpm:user:2:" + suffix
	redisKey := rateLimitPrefix + key
	redisChild := rateLimitPrefix + child
	redisRepair := rateLimitPrefix + repair
	t.Cleanup(func() { _ = client.Del(context.Background(), redisKey, redisChild, redisRepair).Err() })

	// The first request opens a full window instead of a wall-clock bucket.
	check := []common.RateCheck{{Key: key, Limit: 5, Weight: 1}}
	require.Equal(t, -1, limiter.AllowBatch(check, time.Minute))
	firstTTL, err := client.PTTL(context.Background(), redisKey).Result()
	require.NoError(t, err)
	assert.Greater(t, firstTTL, time.Minute-time.Second)
	assert.LessOrEqual(t, firstTTL, time.Minute)

	// A later request keeps the current window and does not extend it.
	time.Sleep(20 * time.Millisecond)
	require.Equal(t, -1, limiter.AllowBatch(check, time.Minute))
	secondTTL, err := client.PTTL(context.Background(), redisKey).Result()
	require.NoError(t, err)
	assert.Less(t, secondTTL, firstTTL)

	// A key created mid-window inherits the remaining TTL of its parent.
	require.NoError(t, client.PExpire(context.Background(), redisKey, 10*time.Second).Err())
	require.Equal(t, -1, limiter.AllowBatch([]common.RateCheck{
		{Key: key, Limit: 5, Weight: 1},
		{Key: child, Limit: 5, Weight: 1},
	}, time.Minute))
	parentTTL, err := client.PTTL(context.Background(), redisKey).Result()
	require.NoError(t, err)
	childTTL, err := client.PTTL(context.Background(), redisChild).Result()
	require.NoError(t, err)
	assert.LessOrEqual(t, parentTTL, 10*time.Second)
	assert.LessOrEqual(t, childTTL, 10*time.Second)
	assert.InDelta(t, float64(parentTTL), float64(childTTL), float64(time.Second))

	// A counter missing its TTL is repaired rather than staying limited forever.
	require.NoError(t, client.Set(context.Background(), redisRepair, 1, 0).Err())
	require.Equal(t, -1, limiter.AllowBatch([]common.RateCheck{{Key: repair, Limit: 5, Weight: 1}}, time.Minute))
	repairTTL, err := client.PTTL(context.Background(), redisRepair).Result()
	require.NoError(t, err)
	assert.Greater(t, repairTTL, time.Minute-time.Second)
	assert.LessOrEqual(t, repairTTL, time.Minute)
}

func TestRedisRateLimiterAddTokensKeepsWindow(t *testing.T) {
	addr := redisTestAddr(t)
	client := newRedisClient(addr)
	require.NotNil(t, client)
	limiter := NewRedisRateLimiter(addr)
	require.NotNil(t, limiter)

	suffix := fmt.Sprintf("%s:%d", t.Name(), time.Now().UnixNano())
	parent := "tpm:org:1:" + suffix
	child := parent + ":user:2"
	repair := "tpm:user:3:" + suffix
	redisKeys := []string{rateLimitPrefix + parent, rateLimitPrefix + child, rateLimitPrefix + repair}
	t.Cleanup(func() { _ = client.Del(context.Background(), redisKeys...).Err() })

	require.Equal(t, -1, limiter.AllowBatch([]common.RateCheck{
		{Key: parent, Limit: 1000, Weight: 10},
		{Key: child, Limit: 1000, Weight: 10},
	}, time.Minute))
	require.NoError(t, client.PExpire(context.Background(), redisKeys[0], 10*time.Second).Err())
	require.NoError(t, client.PExpire(context.Background(), redisKeys[1], 10*time.Second).Err())

	limiter.AddTokens([]string{parent, child}, 85, time.Minute)
	parentValue, err := client.Get(context.Background(), redisKeys[0]).Int()
	require.NoError(t, err)
	assert.Equal(t, 95, parentValue)
	childValue, err := client.Get(context.Background(), redisKeys[1]).Int()
	require.NoError(t, err)
	assert.Equal(t, 95, childValue)
	parentTTL, err := client.PTTL(context.Background(), redisKeys[0]).Result()
	require.NoError(t, err)
	assert.LessOrEqual(t, parentTTL, 10*time.Second, "settlement keeps the admitting window TTL")
	assert.Greater(t, parentTTL, time.Duration(0))

	// A counter missing its TTL is repaired instead of increasing forever.
	require.NoError(t, client.Set(context.Background(), redisKeys[2], 5, 0).Err())
	limiter.AddTokens([]string{repair}, 7, time.Minute)
	repairValue, err := client.Get(context.Background(), redisKeys[2]).Int()
	require.NoError(t, err)
	assert.Equal(t, 12, repairValue)
	repairTTL, err := client.PTTL(context.Background(), redisKeys[2]).Result()
	require.NoError(t, err)
	assert.Greater(t, repairTTL, time.Minute-time.Second)
	assert.LessOrEqual(t, repairTTL, time.Minute)
}

func TestTrafficLimitCacheReadsAndInvalidates(t *testing.T) {
	addr := redisTestAddr(t)
	client := newRedisClient(addr)
	require.NotNil(t, client)
	cache := NewTrafficLimitCache(addr)
	require.NotNil(t, cache)

	tokenID := time.Now().UnixNano()
	key := trafficLimitPrefix + fmt.Sprintf("token:%d", tokenID)
	t.Cleanup(func() { _ = client.Del(context.Background(), key).Err() })

	_, ok := cache.GetToken(tokenID)
	assert.False(t, ok)
	rpm, tpm := 12, 34
	cache.SetToken(tokenID, TrafficLimit{RPM: &rpm, TPM: &tpm})
	limit, ok := cache.GetToken(tokenID)
	require.True(t, ok)
	assert.Equal(t, TrafficLimit{RPM: &rpm, TPM: &tpm}, limit)
	cache.InvalidateToken(tokenID)
	_, ok = cache.GetToken(tokenID)
	assert.False(t, ok)
}
