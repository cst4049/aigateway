package api

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRateLimiterCountsRequests(t *testing.T) {
	limiter := NewRateLimiter()
	require.True(t, limiter.Allow("key", 3, time.Minute))
	require.True(t, limiter.Allow("key", 3, time.Minute))
	require.True(t, limiter.Allow("key", 3, time.Minute))
	assert.False(t, limiter.Allow("key", 3, time.Minute), "a fourth request exceeds the budget")
	assert.True(t, limiter.Allow("other", 1, time.Minute), "keys keep independent budgets")
}

func TestRateLimiterWeighsTokens(t *testing.T) {
	limiter := NewRateLimiter()
	require.True(t, limiter.AllowTokens("member:tpm", 10, 6, time.Minute))
	assert.False(t, limiter.AllowTokens("member:tpm", 10, 5, time.Minute), "6+5 exceeds the token budget")
	require.True(t, limiter.AllowTokens("member:tpm", 10, 4, time.Minute), "4 more tokens still fit")

	require.True(t, limiter.AllowTokens("zero-weight", 2, 0, time.Minute), "a zero weight still counts as one")
	assert.False(t, limiter.AllowTokens("zero-weight", 2, 2, time.Minute))
}

func TestRateLimiterReleasesExpiredWeight(t *testing.T) {
	limiter := NewRateLimiter()
	require.True(t, limiter.AllowTokens("window", 2, 2, 30*time.Millisecond))
	assert.False(t, limiter.AllowTokens("window", 2, 1, 30*time.Millisecond))
	time.Sleep(50 * time.Millisecond)
	assert.True(t, limiter.AllowTokens("window", 2, 1, 30*time.Millisecond), "weight older than the window is released")
}

func TestRateLimiterUnlimited(t *testing.T) {
	limiter := NewRateLimiter()
	for range 5 {
		require.True(t, limiter.Allow("unlimited", 0, time.Minute), "a zero limit means unlimited")
	}
	limiter.Reset("unlimited")
	require.True(t, limiter.Allow("unlimited", 1, time.Minute))
}
