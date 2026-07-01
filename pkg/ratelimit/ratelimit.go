// Package ratelimit implements a distributed token-bucket rate limiter backed by
// Redis. It runs the refill+consume logic inside a single Lua script so the
// read-modify-write is atomic on the Redis server — critical when many app
// instances share one Redis and would otherwise race on the same bucket.
//
// Token bucket (vs. fixed window): a bucket holds up to `capacity` tokens and
// refills at `refillRate` tokens/sec. Each request consumes one token; if none
// are available it is rejected. This smooths bursts (a client may spend the full
// bucket at once) while bounding the sustained rate, and — unlike a fixed
// window — it has no boundary spike where 2x the limit slips through across the
// window edge.
package ratelimit

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

// tokenBucketScript atomically refills and attempts to consume one token.
// KEYS[1] = bucket key
// ARGV[1] = capacity, ARGV[2] = refill rate (tokens/sec)
// ARGV[3] = now (unix seconds, float), ARGV[4] = requested tokens
// Returns {allowed(0|1), tokens_remaining}.
const tokenBucketScript = `
local capacity   = tonumber(ARGV[1])
local rate       = tonumber(ARGV[2])
local now        = tonumber(ARGV[3])
local requested  = tonumber(ARGV[4])

local data = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
local tokens = tonumber(data[1])
local ts = tonumber(data[2])
if tokens == nil then
  tokens = capacity
  ts = now
end

-- Refill based on elapsed time since the last update.
local delta = math.max(0, now - ts)
tokens = math.min(capacity, tokens + delta * rate)

local allowed = 0
if tokens >= requested then
  tokens = tokens - requested
  allowed = 1
end

redis.call('HMSET', KEYS[1], 'tokens', tokens, 'ts', now)
-- Expire idle buckets: time to fully refill, plus a small margin.
local ttl = math.ceil(capacity / rate) + 1
redis.call('EXPIRE', KEYS[1], ttl)

return {allowed, tokens}
`

// Limiter is a reusable token-bucket limiter bound to a Redis client.
type Limiter struct {
	rdb      *redis.Client
	script   *redis.Script
	capacity int
	rate     float64
}

// New creates a limiter allowing bursts up to capacity and a sustained rate of
// refillPerSec tokens per second.
func New(rdb *redis.Client, capacity int, refillPerSec float64) *Limiter {
	return &Limiter{
		rdb:      rdb,
		script:   redis.NewScript(tokenBucketScript),
		capacity: capacity,
		rate:     refillPerSec,
	}
}

// Result reports the outcome of an Allow check.
type Result struct {
	Allowed   bool
	Remaining int
}

// Allow attempts to consume one token from the bucket identified by key.
func (l *Limiter) Allow(ctx context.Context, key string) (Result, error) {
	now := float64(time.Now().UnixNano()) / 1e9
	res, err := l.script.Run(ctx, l.rdb, []string{key},
		l.capacity, l.rate, now, 1).Result()
	if err != nil {
		return Result{}, err
	}
	vals, ok := res.([]interface{})
	if !ok || len(vals) != 2 {
		return Result{Allowed: true}, nil // fail open on unexpected shape
	}
	allowed, _ := vals[0].(int64)
	remaining, _ := vals[1].(int64)
	return Result{Allowed: allowed == 1, Remaining: int(remaining)}, nil
}
