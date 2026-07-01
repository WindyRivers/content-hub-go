package cache

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// CounterCache manages the like/comment counters that live in Redis on the hot
// path. Writing every like straight to MySQL would turn a cheap social action
// into a row-level UPDATE with lock contention on the same hot post row — under
// a celebrity post that becomes a serialization bottleneck. Instead we INCR a
// Redis key (a single in-memory atomic op) and mark the post dirty; a periodic
// job flushes the delta back to MySQL. Redis is the read source of truth while
// the post is hot; MySQL is the durable backstop.
type CounterCache struct {
	rdb *redis.Client
}

func NewCounterCache(rdb *redis.Client) *CounterCache {
	return &CounterCache{rdb: rdb}
}

// counterTTL keeps idle counters from living forever in Redis. On expiry the
// value is reloaded from MySQL by the service's lazy initialisation path.
const counterTTL = 24 * time.Hour

// IncrLike atomically increments the like counter and returns the new value,
// marking the post dirty for the flush job.
func (c *CounterCache) IncrLike(ctx context.Context, postID uint) (int64, error) {
	return c.incr(ctx, PostLikeCountKey(postID), postID, 1)
}

// DecrLike atomically decrements (floored at zero) and marks the post dirty.
func (c *CounterCache) DecrLike(ctx context.Context, postID uint) (int64, error) {
	return c.incr(ctx, PostLikeCountKey(postID), postID, -1)
}

// IncrComment atomically increments the comment counter.
func (c *CounterCache) IncrComment(ctx context.Context, postID uint) (int64, error) {
	return c.incr(ctx, PostCommentCountKey(postID), postID, 1)
}

func (c *CounterCache) incr(ctx context.Context, key string, postID uint, delta int64) (int64, error) {
	pipe := c.rdb.TxPipeline()
	incr := pipe.IncrBy(ctx, key, delta)
	pipe.Expire(ctx, key, counterTTL)
	pipe.SAdd(ctx, DirtyCountersKey(), postID)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, err
	}
	v := incr.Val()
	// Guard against a counter going negative if Redis was reset mid-flight.
	if v < 0 {
		c.rdb.Set(ctx, key, 0, counterTTL)
		return 0, nil
	}
	return v, nil
}

// EnsureCounter seeds a counter key from the MySQL value only if it is missing,
// so a cache-cold post reports the correct baseline. SetNX makes this safe under
// concurrent readers.
func (c *CounterCache) EnsureCounter(ctx context.Context, key string, dbValue int64) error {
	return c.rdb.SetNX(ctx, key, dbValue, counterTTL).Err()
}

// GetCount reads a counter, returning (value, true) on hit and (0, false) on a
// cache miss so the caller can lazily seed it from MySQL.
func (c *CounterCache) GetCount(ctx context.Context, key string) (int64, bool, error) {
	v, err := c.rdb.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, false, err
	}
	return n, true, nil
}

// GetLikeCount / GetCommentCount are typed convenience wrappers.
func (c *CounterCache) GetLikeCount(ctx context.Context, postID uint) (int64, bool, error) {
	return c.GetCount(ctx, PostLikeCountKey(postID))
}

func (c *CounterCache) GetCommentCount(ctx context.Context, postID uint) (int64, bool, error) {
	return c.GetCount(ctx, PostCommentCountKey(postID))
}

// SeedLikeCount / SeedCommentCount lazily initialise counters from MySQL.
func (c *CounterCache) SeedLikeCount(ctx context.Context, postID uint, dbValue int64) error {
	return c.EnsureCounter(ctx, PostLikeCountKey(postID), dbValue)
}

func (c *CounterCache) SeedCommentCount(ctx context.Context, postID uint, dbValue int64) error {
	return c.EnsureCounter(ctx, PostCommentCountKey(postID), dbValue)
}

// MarkLiked / MarkUnliked / HasLiked back the idempotency pre-check and the
// per-user "liked" flag using a Redis set of user ids per post.
func (c *CounterCache) MarkLiked(ctx context.Context, postID, userID uint) error {
	return c.rdb.SAdd(ctx, UserLikedKey(postID), userID).Err()
}

func (c *CounterCache) MarkUnliked(ctx context.Context, postID, userID uint) error {
	return c.rdb.SRem(ctx, UserLikedKey(postID), userID).Err()
}

func (c *CounterCache) HasLiked(ctx context.Context, postID, userID uint) (bool, error) {
	return c.rdb.SIsMember(ctx, UserLikedKey(postID), userID).Result()
}

// DrainDirty pops all dirty post ids for the flush job to process. Using SPOP in
// a loop (rather than SMEMBERS+DEL) avoids losing likes that arrive between the
// read and the delete.
func (c *CounterCache) DrainDirty(ctx context.Context, max int64) ([]uint, error) {
	res, err := c.rdb.SPopN(ctx, DirtyCountersKey(), max).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}
	ids := make([]uint, 0, len(res))
	for _, s := range res {
		if n, err := strconv.ParseUint(s, 10, 64); err == nil {
			ids = append(ids, uint(n))
		}
	}
	return ids, nil
}

// ReAddDirty puts ids back on the dirty set if a flush failed, so no update is
// silently dropped.
func (c *CounterCache) ReAddDirty(ctx context.Context, ids []uint) error {
	if len(ids) == 0 {
		return nil
	}
	members := make([]interface{}, len(ids))
	for i, id := range ids {
		members[i] = id
	}
	return c.rdb.SAdd(ctx, DirtyCountersKey(), members...).Err()
}
