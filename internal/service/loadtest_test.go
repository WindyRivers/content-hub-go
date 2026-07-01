package service

import (
	"context"
	"fmt"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WindyRivers/content-hub-go/internal/model"
)

// TestLoadFeed is an in-process load test of the read-heavy feed hot path. It is
// skipped in normal runs and enabled with LOADTEST=1, so `go test` stays fast.
//
// What it measures: PostService.GlobalFeed end to end — cursor decoding, the
// keyset page query, author batch-loading, and the per-post live-count overlay
// against a real (in-memory) Redis via miniredis. What it does NOT measure: the
// Gin/HTTP layer and a real MySQL round-trip (repositories are in-memory here).
// The numbers are therefore an upper bound representing the cache-warm path and
// serve as a relative baseline for Project 4's optimisation work; the shell
// script scripts/loadtest.sh drives the full stack over HTTP for absolute
// numbers.
//
//	Run: LOADTEST=1 go test ./internal/service/ -run TestLoadFeed -v -count=1
func TestLoadFeed(t *testing.T) {
	if os.Getenv("LOADTEST") != "1" {
		t.Skip("set LOADTEST=1 to run the feed load test")
	}

	rig := newPostTestRig(t)
	ctx := context.Background()

	// Seed 50 authors and 1,000 posts.
	const posts = 1000
	authors := make([]uint, 0, 50)
	for i := 0; i < 50; i++ {
		authors = append(authors, rig.users.seed(mockUser(fmt.Sprintf("author%d", i))).ID)
	}
	for i := 0; i < posts; i++ {
		rig.posts.seed(&model.Post{
			UserID:       authors[i%len(authors)],
			Title:        fmt.Sprintf("post %d", i),
			Content:      "the quick brown fox jumps over the lazy dog",
			LikeCount:    int64(i % 100),
			CommentCount: int64(i % 20),
		})
	}

	const (
		workers  = 64
		duration = 5 * time.Second
	)

	var (
		total     int64
		latencies = make([][]time.Duration, workers)
		wg        sync.WaitGroup
		deadline  = time.Now().Add(duration)
	)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			local := make([]time.Duration, 0, 4096)
			for time.Now().Before(deadline) {
				start := time.Now()
				// Half first-page, half deeper pages to exercise the cursor path.
				cursor := ""
				if atomic.LoadInt64(&total)%2 == 0 {
					cursor = encodeCursor(uint(500))
				}
				if _, err := rig.post.GlobalFeed(ctx, cursor, 20, 0); err != nil {
					t.Errorf("feed error: %v", err)
					return
				}
				local = append(local, time.Since(start))
				atomic.AddInt64(&total, 1)
			}
			latencies[id] = local
		}(w)
	}
	wg.Wait()

	// Flatten and sort latencies for percentile computation.
	var all []time.Duration
	for _, l := range latencies {
		all = append(all, l...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })

	pct := func(p float64) time.Duration {
		if len(all) == 0 {
			return 0
		}
		idx := int(p / 100 * float64(len(all)))
		if idx >= len(all) {
			idx = len(all) - 1
		}
		return all[idx]
	}

	qps := float64(total) / duration.Seconds()
	t.Logf("\n==== Feed load test (in-process, cache-warm) ====")
	t.Logf("workers=%d duration=%s posts=%d", workers, duration, posts)
	t.Logf("requests=%d  QPS=%.0f", total, qps)
	t.Logf("p50=%s  p90=%s  p95=%s  p99=%s  max=%s",
		pct(50).Round(time.Microsecond),
		pct(90).Round(time.Microsecond),
		pct(95).Round(time.Microsecond),
		pct(99).Round(time.Microsecond),
		pct(100).Round(time.Microsecond),
	)
}
