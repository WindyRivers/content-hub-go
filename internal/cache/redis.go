// Package cache wraps the Redis client and implements the caching patterns the
// service layer relies on: cache-aside for post details (with negative caching
// to stop cache penetration) and INCR/DECR counters for likes and comments.
package cache

import (
	"context"
	"time"

	"github.com/WindyRivers/content-hub-go/internal/config"
	"github.com/redis/go-redis/v9"
)

// NewClient builds and pings a Redis client.
func NewClient(cfg *config.Config) (*redis.Client, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.Redis.Addr,
		Password: cfg.Redis.Password,
		DB:       cfg.Redis.DB,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		return nil, err
	}
	return rdb, nil
}

// Key builders centralise the Redis key schema so it is documented in one place.
const (
	keyPrefix = "ch:"
)

// PostDetailKey caches the serialized post detail JSON.
func PostDetailKey(postID uint) string {
	return keyPrefix + "post:" + itoa(postID)
}

// PostLikeCountKey holds the authoritative live like counter for a post.
func PostLikeCountKey(postID uint) string {
	return keyPrefix + "post:" + itoa(postID) + ":likes"
}

// PostCommentCountKey holds the live comment counter for a post.
func PostCommentCountKey(postID uint) string {
	return keyPrefix + "post:" + itoa(postID) + ":comments"
}

// DirtyCountersKey is a set of post IDs whose Redis counters have drifted from
// MySQL and need flushing back by the sync job.
func DirtyCountersKey() string {
	return keyPrefix + "counters:dirty"
}

// UserLikedKey is a per-user set marking whether they liked a post. It backs the
// "liked" flag without hitting MySQL, and is a fast idempotency pre-check.
func UserLikedKey(postID uint) string {
	return keyPrefix + "post:" + itoa(postID) + ":likers"
}

func itoa(u uint) string {
	// Small, allocation-light unsigned itoa.
	if u == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for u > 0 {
		i--
		buf[i] = byte('0' + u%10)
		u /= 10
	}
	return string(buf[i:])
}
