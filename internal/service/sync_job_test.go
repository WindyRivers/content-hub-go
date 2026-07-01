package service

import (
	"context"
	"testing"
	"time"

	"github.com/WindyRivers/content-hub-go/internal/dto"
	"github.com/WindyRivers/content-hub-go/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCounterSyncJob_FlushesToDB proves the eventual-consistency loop: likes and
// comments bumped in Redis are flushed back into the post's denormalized columns
// by the sync job, and the dirty set is drained so the same post is not
// reprocessed forever.
func TestCounterSyncJob_FlushesToDB(t *testing.T) {
	posts := newPostRepoMock()
	likes := newLikeRepoMock()
	comments := newCommentRepoMock()
	users := newUserRepoMock()
	_, counters, _ := newMiniRedis(t)

	interaction := NewInteractionService(posts, likes, comments, users, counters)
	ctx := context.Background()

	author := users.seed(mockUser("author"))
	post := posts.seed(&model.Post{UserID: author.ID, Title: "hot"})

	// Generate some activity: 3 distinct likes and 2 comments.
	for i := 0; i < 3; i++ {
		_, err := interaction.Like(ctx, uint(100+i), post.ID)
		require.NoError(t, err)
	}
	_, err := interaction.Comment(ctx, author.ID, post.ID, dto.CreateCommentRequest{Content: "first"})
	require.NoError(t, err)
	_, err = interaction.Comment(ctx, author.ID, post.ID, dto.CreateCommentRequest{Content: "second"})
	require.NoError(t, err)

	// Before the flush the DB columns are still zero (Redis is authoritative).
	before, _ := posts.GetByID(ctx, post.ID)
	assert.Equal(t, int64(0), before.LikeCount)
	assert.Equal(t, int64(0), before.CommentCount)

	// Run one flush cycle.
	job := NewCounterSyncJob(posts, counters, time.Second)
	job.flushOnce(ctx)

	after, _ := posts.GetByID(ctx, post.ID)
	assert.Equal(t, int64(3), after.LikeCount, "like count must be flushed to MySQL")
	assert.Equal(t, int64(2), after.CommentCount, "comment count must be flushed to MySQL")

	// The dirty set is now empty, so a second flush is a no-op (idempotent).
	job.flushOnce(ctx)
	after2, _ := posts.GetByID(ctx, post.ID)
	assert.Equal(t, int64(3), after2.LikeCount)
}
