package service

import (
	"context"
	"time"

	"github.com/WindyRivers/content-hub-go/internal/cache"
	"github.com/WindyRivers/content-hub-go/internal/repository"
	"github.com/WindyRivers/content-hub-go/pkg/logger"
	"go.uber.org/zap"
)

// CounterSyncJob periodically flushes the live Redis like/comment counters back
// into MySQL, giving the system eventual consistency between the hot cache and
// the durable store.
//
// Consistency model: Redis is the write-path source of truth for counts while a
// post is active; MySQL trails behind by at most one flush interval. This is an
// acceptable trade because counts are non-critical, high-volume, and tolerant of
// brief staleness — the alternative (synchronous MySQL UPDATE per like) does not
// scale under a viral post. On top of the periodic flush, the counters are
// re-seeded from MySQL whenever a cold post is read, so a Redis flush/restart
// never loses more than the un-flushed delta. Project 2 will replace this poller
// with an event-driven Kafka consumer for the same effect with lower latency.
type CounterSyncJob struct {
	posts    repository.PostRepository
	counters *cache.CounterCache
	interval time.Duration
	batch    int64
}

func NewCounterSyncJob(posts repository.PostRepository, counters *cache.CounterCache, interval time.Duration) *CounterSyncJob {
	if interval <= 0 {
		interval = 10 * time.Second
	}
	return &CounterSyncJob{
		posts:    posts,
		counters: counters,
		interval: interval,
		batch:    500,
	}
}

// Run blocks until ctx is cancelled, flushing on each tick. Intended to be
// launched in its own goroutine.
func (j *CounterSyncJob) Run(ctx context.Context) {
	ticker := time.NewTicker(j.interval)
	defer ticker.Stop()
	logger.L().Info("counter sync job started", zap.Duration("interval", j.interval))
	for {
		select {
		case <-ctx.Done():
			// Best-effort final flush so a graceful shutdown does not strand a
			// batch of un-persisted counts.
			j.flushOnce(context.Background())
			logger.L().Info("counter sync job stopped")
			return
		case <-ticker.C:
			j.flushOnce(ctx)
		}
	}
}

// flushOnce drains the dirty set and writes each post's current counters to
// MySQL. Ids whose flush fails are re-queued so no update is lost.
func (j *CounterSyncJob) flushOnce(ctx context.Context) {
	ids, err := j.counters.DrainDirty(ctx, j.batch)
	if err != nil {
		logger.L().Warn("failed to drain dirty counters", zap.Error(err))
		return
	}
	if len(ids) == 0 {
		return
	}
	var failed []uint
	for _, id := range ids {
		likeCount, likeOK, _ := j.counters.GetLikeCount(ctx, id)
		commentCount, commentOK, _ := j.counters.GetCommentCount(ctx, id)
		if !likeOK && !commentOK {
			continue // counters expired; nothing to flush
		}
		if err := j.posts.SyncCounts(ctx, id, likeCount, commentCount); err != nil {
			logger.L().Warn("failed to sync counts", zap.Uint("post_id", id), zap.Error(err))
			failed = append(failed, id)
		}
	}
	if len(failed) > 0 {
		_ = j.counters.ReAddDirty(ctx, failed)
	}
	logger.L().Debug("counter sync flush complete",
		zap.Int("processed", len(ids)), zap.Int("failed", len(failed)))
}
