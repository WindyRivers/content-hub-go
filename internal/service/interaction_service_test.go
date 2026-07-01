package service

import (
	"context"
	"sync"
	"testing"

	"github.com/WindyRivers/content-hub-go/internal/dto"
	"github.com/WindyRivers/content-hub-go/internal/model"
	"github.com/WindyRivers/content-hub-go/pkg/response"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newInteractionService(t *testing.T) (*InteractionService, *postRepoMock, *likeRepoMock, *commentRepoMock, *userRepoMock) {
	posts := newPostRepoMock()
	likes := newLikeRepoMock()
	comments := newCommentRepoMock()
	users := newUserRepoMock()
	_, counters, _ := newMiniRedis(t)
	return NewInteractionService(posts, likes, comments, users, counters), posts, likes, comments, users
}

func TestLike_Idempotent_Sequential(t *testing.T) {
	svc, posts, likes, _, users := newInteractionService(t)
	ctx := context.Background()
	author := users.seed(mockUser("author"))
	post := posts.seed(&model.Post{UserID: author.ID, Title: "hello"})

	// First like counts.
	count, err := svc.Like(ctx, 42, post.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(1), count)

	// Repeated likes are no-ops: the count stays at 1.
	for i := 0; i < 5; i++ {
		count, err = svc.Like(ctx, 42, post.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(1), count)
	}

	dbCount, _ := likes.CountByPost(ctx, post.ID)
	assert.Equal(t, int64(1), dbCount)
}

// TestLike_Concurrent_SameUser is the acceptance-criteria scenario: 100 rapid
// repeated likes from the SAME user on the SAME post must leave the count at
// exactly 1 with no corruption, proving the unique-index idempotency guard holds
// under concurrency.
func TestLike_Concurrent_SameUser(t *testing.T) {
	svc, posts, likes, _, users := newInteractionService(t)
	ctx := context.Background()
	author := users.seed(mockUser("author"))
	post := posts.seed(&model.Post{UserID: author.ID, Title: "viral"})

	const n = 100
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			_, _ = svc.Like(ctx, 7, post.ID)
		}()
	}
	wg.Wait()

	// Redis counter must be exactly 1.
	liveCount, ok, err := svc.counters.GetLikeCount(ctx, post.ID)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, int64(1), liveCount, "redis like counter must not be corrupted")

	// Durable likes table must hold exactly one row.
	dbCount, _ := likes.CountByPost(ctx, post.ID)
	assert.Equal(t, int64(1), dbCount, "exactly one durable like row expected")
}

// TestLike_Concurrent_DistinctUsers checks that 100 DIFFERENT users liking the
// same post yields exactly 100.
func TestLike_Concurrent_DistinctUsers(t *testing.T) {
	svc, posts, likes, _, users := newInteractionService(t)
	ctx := context.Background()
	author := users.seed(mockUser("author"))
	post := posts.seed(&model.Post{UserID: author.ID, Title: "popular"})

	const n = 100
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		uid := uint(1000 + i)
		go func() {
			defer wg.Done()
			_, _ = svc.Like(ctx, uid, post.ID)
		}()
	}
	wg.Wait()

	liveCount, ok, _ := svc.counters.GetLikeCount(ctx, post.ID)
	require.True(t, ok)
	assert.Equal(t, int64(100), liveCount)
	dbCount, _ := likes.CountByPost(ctx, post.ID)
	assert.Equal(t, int64(100), dbCount)
}

func TestUnlike(t *testing.T) {
	svc, posts, _, _, users := newInteractionService(t)
	ctx := context.Background()
	author := users.seed(mockUser("author"))
	post := posts.seed(&model.Post{UserID: author.ID, Title: "hello"})

	_, err := svc.Like(ctx, 5, post.ID)
	require.NoError(t, err)
	count, err := svc.Unlike(ctx, 5, post.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(0), count)

	// Unliking again is a no-op and never goes negative.
	count, err = svc.Unlike(ctx, 5, post.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(0), count)
}

func TestLike_PostNotFound(t *testing.T) {
	svc, _, _, _, _ := newInteractionService(t)
	_, err := svc.Like(context.Background(), 1, 404)
	require.Error(t, err)
	assert.Equal(t, response.CodePostNotFound, response.AsAppError(err).Code)
}

func TestComment_AndReply(t *testing.T) {
	svc, posts, _, _, users := newInteractionService(t)
	ctx := context.Background()
	author := users.seed(mockUser("author"))
	commenter := users.seed(mockUser("commenter"))
	post := posts.seed(&model.Post{UserID: author.ID, Title: "hello"})

	top, err := svc.Comment(ctx, commenter.ID, post.ID, dto.CreateCommentRequest{Content: "nice post"})
	require.NoError(t, err)
	assert.Equal(t, "nice post", top.Content)
	assert.Nil(t, top.ParentID)

	reply, err := svc.Comment(ctx, author.ID, post.ID, dto.CreateCommentRequest{Content: "thanks!", ParentID: &top.ID})
	require.NoError(t, err)
	require.NotNil(t, reply.ParentID)
	assert.Equal(t, top.ID, *reply.ParentID)

	// Comment counter incremented twice.
	cc, ok, _ := svc.counters.GetCommentCount(ctx, post.ID)
	require.True(t, ok)
	assert.Equal(t, int64(2), cc)

	// Listing returns the top-level comment with its reply nested.
	page, err := svc.ListComments(ctx, post.ID, "", 20)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Len(t, page.Items[0].Replies, 1)
	assert.Equal(t, "thanks!", page.Items[0].Replies[0].Content)
}

func TestComment_ThirdLevelRejected(t *testing.T) {
	svc, posts, _, _, users := newInteractionService(t)
	ctx := context.Background()
	author := users.seed(mockUser("author"))
	post := posts.seed(&model.Post{UserID: author.ID, Title: "hello"})

	top, err := svc.Comment(ctx, author.ID, post.ID, dto.CreateCommentRequest{Content: "root"})
	require.NoError(t, err)
	reply, err := svc.Comment(ctx, author.ID, post.ID, dto.CreateCommentRequest{Content: "lvl2", ParentID: &top.ID})
	require.NoError(t, err)

	// Replying to a reply must be rejected (two-level limit).
	_, err = svc.Comment(ctx, author.ID, post.ID, dto.CreateCommentRequest{Content: "lvl3", ParentID: &reply.ID})
	require.Error(t, err)
	assert.Equal(t, response.CodeBadRequest, response.AsAppError(err).Code)
}
