package ratelimit

import (
	"context"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newLimiter(t *testing.T, capacity int, rate float64) (*Limiter, *miniredis.Miniredis) {
	t.Helper()
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return New(rdb, capacity, rate), mr
}

func TestLimiter_AllowsBurstThenBlocks(t *testing.T) {
	// Capacity 3, refill 1/sec. The first 3 requests pass, the 4th is blocked.
	limiter, _ := newLimiter(t, 3, 1)
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		res, err := limiter.Allow(ctx, "user:1")
		require.NoError(t, err)
		assert.True(t, res.Allowed, "request %d should be allowed", i+1)
	}
	res, err := limiter.Allow(ctx, "user:1")
	require.NoError(t, err)
	assert.False(t, res.Allowed, "4th request should be blocked once the bucket is empty")
}

func TestLimiter_ReportsRemaining(t *testing.T) {
	limiter, _ := newLimiter(t, 5, 1)
	ctx := context.Background()
	res, err := limiter.Allow(ctx, "k")
	require.NoError(t, err)
	assert.True(t, res.Allowed)
	// Started full at 5, consumed 1 → 4 remaining.
	assert.Equal(t, 4, res.Remaining)
}

func TestLimiter_SeparateKeysAreIndependent(t *testing.T) {
	limiter, _ := newLimiter(t, 1, 1)
	ctx := context.Background()

	a, _ := limiter.Allow(ctx, "a")
	assert.True(t, a.Allowed)
	// Different key has its own bucket.
	b, _ := limiter.Allow(ctx, "b")
	assert.True(t, b.Allowed)
	// Same key "a" is now empty.
	a2, _ := limiter.Allow(ctx, "a")
	assert.False(t, a2.Allowed)
}
