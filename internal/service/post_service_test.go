package service

import (
	"context"
	"testing"

	"github.com/WindyRivers/content-hub-go/internal/cache"
	"github.com/WindyRivers/content-hub-go/internal/dto"
	"github.com/WindyRivers/content-hub-go/internal/model"
	"github.com/WindyRivers/content-hub-go/pkg/response"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// postTestRig bundles a PostService and an InteractionService that SHARE the
// same repositories and the same Redis-backed counter cache, so tests can
// exercise the interaction-then-read cache-consistency path realistically.
type postTestRig struct {
	post        *PostService
	interaction *InteractionService
	posts       *postRepoMock
	users       *userRepoMock
	likes       *likeRepoMock
	counters    *cache.CounterCache
	postCache   *cache.PostCache
}

func newPostTestRig(t *testing.T) *postTestRig {
	posts := newPostRepoMock()
	users := newUserRepoMock()
	follows := newFollowRepoMock()
	likes := newLikeRepoMock()
	comments := newCommentRepoMock()
	_, counters, postCache := newMiniRedis(t)

	return &postTestRig{
		post:        NewPostService(posts, users, follows, likes, postCache, counters),
		interaction: NewInteractionService(posts, likes, comments, users, counters),
		posts:       posts,
		users:       users,
		likes:       likes,
		counters:    counters,
		postCache:   postCache,
	}
}

func TestGetDetail_CacheAside_MissThenHit(t *testing.T) {
	rig := newPostTestRig(t)
	ctx := context.Background()
	author := rig.users.seed(mockUser("author"))
	post := rig.posts.seed(&model.Post{UserID: author.ID, Title: "cached", Content: "body"})

	// First read is a cache miss → hits the DB and populates the cache.
	before := rig.posts.getByIDHits
	d1, err := rig.post.GetDetail(ctx, post.ID, 0)
	require.NoError(t, err)
	assert.Equal(t, "cached", d1.Title)
	assert.Equal(t, before+1, rig.posts.getByIDHits)

	// Second read is served from cache → no additional DB hit.
	d2, err := rig.post.GetDetail(ctx, post.ID, 0)
	require.NoError(t, err)
	assert.Equal(t, "cached", d2.Title)
	assert.Equal(t, before+1, rig.posts.getByIDHits, "second read must be a cache hit")
}

// TestGetDetail_NegativeCache verifies the cache-penetration guard: a request
// for a non-existent post is answered from a tombstone on the second call
// without a second DB lookup.
func TestGetDetail_NegativeCache(t *testing.T) {
	rig := newPostTestRig(t)
	ctx := context.Background()

	_, err := rig.post.GetDetail(ctx, 9999, 0)
	require.Error(t, err)
	assert.Equal(t, response.CodePostNotFound, response.AsAppError(err).Code)
	hitsAfterFirst := rig.posts.getByIDHits

	// Second lookup for the same missing id must be served by the negative
	// cache — the DB must NOT be queried again.
	_, err = rig.post.GetDetail(ctx, 9999, 0)
	require.Error(t, err)
	assert.Equal(t, hitsAfterFirst, rig.posts.getByIDHits, "negative cache must prevent a second DB hit")
}

// TestLikeThenDetail_CacheConsistency is the required integration scenario:
// after a like, reading the (cached) detail page must show the updated like
// count. The cached body is stale (count 0) but the live Redis counter is
// overlaid, so the response is correct — demonstrating the eventual-consistency
// design between the cached body and the authoritative counter.
func TestLikeThenDetail_CacheConsistency(t *testing.T) {
	rig := newPostTestRig(t)
	ctx := context.Background()
	author := rig.users.seed(mockUser("author"))
	viewer := rig.users.seed(mockUser("viewer"))
	post := rig.posts.seed(&model.Post{UserID: author.ID, Title: "hot"})

	// Warm the cache with the pre-like state (like_count 0).
	d0, err := rig.post.GetDetail(ctx, post.ID, viewer.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(0), d0.LikeCount)
	assert.False(t, d0.Liked)

	// Like it via the interaction service.
	_, err = rig.interaction.Like(ctx, viewer.ID, post.ID)
	require.NoError(t, err)

	// Read the detail again — served from the cached body but with the live
	// counter overlaid, so the count and the per-user liked flag are correct.
	d1, err := rig.post.GetDetail(ctx, post.ID, viewer.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(1), d1.LikeCount, "detail must reflect the new like via the live counter")
	assert.True(t, d1.Liked, "viewer's liked flag must be true")

	// A different viewer sees the count but not a personal like.
	d2, err := rig.post.GetDetail(ctx, post.ID, 4242)
	require.NoError(t, err)
	assert.Equal(t, int64(1), d2.LikeCount)
	assert.False(t, d2.Liked)
}

func TestUpdate_InvalidatesCacheAndRejectsNonOwner(t *testing.T) {
	rig := newPostTestRig(t)
	ctx := context.Background()
	owner := rig.users.seed(mockUser("owner"))
	post := rig.posts.seed(&model.Post{UserID: owner.ID, Title: "old"})

	// Warm cache.
	_, err := rig.post.GetDetail(ctx, post.ID, 0)
	require.NoError(t, err)

	// Non-owner cannot edit.
	newTitle := "new"
	_, err = rig.post.Update(ctx, 9999, post.ID, dto.UpdatePostRequest{Title: &newTitle})
	require.Error(t, err)
	assert.Equal(t, response.CodeForbidden, response.AsAppError(err).Code)

	// Owner edit succeeds and invalidates the cache, so the next read shows it.
	_, err = rig.post.Update(ctx, owner.ID, post.ID, dto.UpdatePostRequest{Title: &newTitle})
	require.NoError(t, err)
	d, err := rig.post.GetDetail(ctx, post.ID, 0)
	require.NoError(t, err)
	assert.Equal(t, "new", d.Title)
}

func TestDelete_OwnerOnly(t *testing.T) {
	rig := newPostTestRig(t)
	ctx := context.Background()
	owner := rig.users.seed(mockUser("owner"))
	post := rig.posts.seed(&model.Post{UserID: owner.ID, Title: "doomed"})

	err := rig.post.Delete(ctx, 9999, post.ID)
	require.Error(t, err)
	assert.Equal(t, response.CodeForbidden, response.AsAppError(err).Code)

	require.NoError(t, rig.post.Delete(ctx, owner.ID, post.ID))
	_, err = rig.post.GetDetail(ctx, post.ID, 0)
	require.Error(t, err)
	assert.Equal(t, response.CodePostNotFound, response.AsAppError(err).Code)
}

func TestGlobalFeed_CursorPagination(t *testing.T) {
	rig := newPostTestRig(t)
	ctx := context.Background()
	author := rig.users.seed(mockUser("author"))
	// Create 5 posts.
	for i := 0; i < 5; i++ {
		rig.posts.seed(&model.Post{UserID: author.ID, Title: "p"})
	}

	// Page size 2 → first page has 2 items and a next cursor.
	page1, err := rig.post.GlobalFeed(ctx, "", 2, 0)
	require.NoError(t, err)
	require.Len(t, page1.Items, 2)
	assert.True(t, page1.HasMore)
	assert.NotEmpty(t, page1.NextCursor)

	// Newest-first: the first item id is greater than the second.
	assert.Greater(t, page1.Items[0].ID, page1.Items[1].ID)

	// Follow the cursor to page 2.
	page2, err := rig.post.GlobalFeed(ctx, page1.NextCursor, 2, 0)
	require.NoError(t, err)
	require.Len(t, page2.Items, 2)
	assert.Less(t, page2.Items[0].ID, page1.Items[1].ID)

	// Last page has the final item and no more.
	page3, err := rig.post.GlobalFeed(ctx, page2.NextCursor, 2, 0)
	require.NoError(t, err)
	require.Len(t, page3.Items, 1)
	assert.False(t, page3.HasMore)
	assert.Empty(t, page3.NextCursor)
}

func TestGlobalFeed_Empty(t *testing.T) {
	rig := newPostTestRig(t)
	page, err := rig.post.GlobalFeed(context.Background(), "", 20, 0)
	require.NoError(t, err)
	assert.Empty(t, page.Items)
	assert.False(t, page.HasMore)
}

func TestFollowingFeed(t *testing.T) {
	posts := newPostRepoMock()
	users := newUserRepoMock()
	follows := newFollowRepoMock()
	likes := newLikeRepoMock()
	_, counters, postCache := newMiniRedis(t)
	svc := NewPostService(posts, users, follows, likes, postCache, counters)
	ctx := context.Background()

	viewer := users.seed(mockUser("viewer"))
	followed := users.seed(mockUser("followed"))
	other := users.seed(mockUser("other"))
	require.NoError(t, follows.Follow(ctx, viewer.ID, followed.ID))

	posts.seed(&model.Post{UserID: followed.ID, Title: "from-followed"})
	posts.seed(&model.Post{UserID: other.ID, Title: "from-other"})

	page, err := svc.FollowingFeed(ctx, viewer.ID, "", 20)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	assert.Equal(t, "from-followed", page.Items[0].Title)
}
