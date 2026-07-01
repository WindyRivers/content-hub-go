package cache

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand"
	"time"

	"github.com/redis/go-redis/v9"
)

// PostCache implements the Cache-Aside pattern for post detail pages plus a
// negative cache to defend against cache penetration.
//
// Cache penetration is when clients repeatedly request keys that do not exist
// (e.g. a scraper hitting random/invalid post ids). Each miss falls through to
// MySQL, so the database absorbs the full attack. We defend by caching a short
// "this id does not exist" tombstone, so subsequent requests for the same bad
// id are served from Redis. A Bloom filter is the alternative (probabilistic
// membership check in front of the cache, near-zero memory per key, no per-id
// tombstone) and is the better choice when the invalid key space is effectively
// unbounded; the trade-off is false positives and the need to rebuild/extend
// the filter as new posts are created. For this project the negative-cache
// approach is simpler and sufficient — see the README for the full discussion.
type PostCache struct {
	rdb *redis.Client
}

func NewPostCache(rdb *redis.Client) *PostCache {
	return &PostCache{rdb: rdb}
}

const (
	// positiveTTL is the base lifetime of a cached post. A random jitter is
	// added per-key to avoid cache avalanche (many keys expiring at once).
	positiveTTL = 10 * time.Minute
	// negativeTTL is short: a not-found tombstone must expire quickly so a post
	// that is later created becomes visible without a long delay.
	negativeTTL = 30 * time.Second
	// tombstone is the sentinel value marking a known-missing post.
	tombstone = "\x00nil"
)

// ErrNotFoundCached signals that a negative-cache tombstone was hit: the caller
// should treat the post as not found without querying MySQL.
var ErrNotFoundCached = errors.New("post known-absent (negative cache)")

// Get returns the raw cached JSON for a post. It distinguishes three outcomes:
//   - (bytes, nil): cache hit, deserialise and return.
//   - (nil, ErrNotFoundCached): negative-cache hit, post does not exist.
//   - (nil, redis.Nil): true miss, caller must load from MySQL.
func (p *PostCache) Get(ctx context.Context, postID uint) ([]byte, error) {
	v, err := p.rdb.Get(ctx, PostDetailKey(postID)).Result()
	if err != nil {
		return nil, err // redis.Nil on a true miss
	}
	if v == tombstone {
		return nil, ErrNotFoundCached
	}
	return []byte(v), nil
}

// Set stores a post's serialized detail with a jittered positive TTL.
func (p *PostCache) Set(ctx context.Context, postID uint, payload interface{}) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return p.rdb.Set(ctx, PostDetailKey(postID), b, jitter(positiveTTL)).Err()
}

// SetMissing writes the negative-cache tombstone for a non-existent post.
func (p *PostCache) SetMissing(ctx context.Context, postID uint) error {
	return p.rdb.Set(ctx, PostDetailKey(postID), tombstone, negativeTTL).Err()
}

// Invalidate removes a cached post so the next read repopulates it. Called after
// edits/deletes. We invalidate rather than update-in-place to avoid a stale
// write racing a concurrent read (the classic double-write inconsistency).
func (p *PostCache) Invalidate(ctx context.Context, postID uint) error {
	return p.rdb.Del(ctx, PostDetailKey(postID)).Err()
}

// jitter spreads expiries by ±20% to prevent cache avalanche.
func jitter(base time.Duration) time.Duration {
	delta := time.Duration(rand.Int63n(int64(base) / 5)) // up to 20%
	return base - delta/2 + delta
}
