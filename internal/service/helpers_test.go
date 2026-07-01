package service

import (
	"testing"

	"github.com/WindyRivers/content-hub-go/internal/cache"
	"github.com/WindyRivers/content-hub-go/internal/model"
	"github.com/WindyRivers/content-hub-go/pkg/hash"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

// mockUser builds a User with a real bcrypt hash of "password1" so login paths
// can be exercised end to end.
func mockUser(username string) *model.User {
	h, _ := hash.Password("password1")
	return &model.User{
		Username:     username,
		Email:        username + "@example.com",
		PasswordHash: h,
	}
}

// newMiniRedis spins up an in-process Redis (miniredis) and returns a connected
// go-redis client plus the cache helpers built on top. Using a real (in-memory)
// Redis rather than a mock means INCR/DECR, SETNX, TTLs and the Lua-free counter
// pipeline all behave exactly as in production.
func newMiniRedis(t *testing.T) (*redis.Client, *cache.CounterCache, *cache.PostCache) {
	t.Helper()
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)

	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	return rdb, cache.NewCounterCache(rdb), cache.NewPostCache(rdb)
}
