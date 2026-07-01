package service

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/WindyRivers/content-hub-go/internal/cache"
	"github.com/WindyRivers/content-hub-go/internal/dto"
	"github.com/WindyRivers/content-hub-go/internal/model"
	"github.com/WindyRivers/content-hub-go/internal/repository"
	"github.com/WindyRivers/content-hub-go/pkg/logger"
	"github.com/WindyRivers/content-hub-go/pkg/response"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// PostService owns content business logic, including the cache-aside read path
// and cursor-paginated feeds.
type PostService struct {
	posts     repository.PostRepository
	users     repository.UserRepository
	follows   repository.FollowRepository
	likes     repository.LikeRepository
	postCache *cache.PostCache
	counters  *cache.CounterCache
}

func NewPostService(
	posts repository.PostRepository,
	users repository.UserRepository,
	follows repository.FollowRepository,
	likes repository.LikeRepository,
	postCache *cache.PostCache,
	counters *cache.CounterCache,
) *PostService {
	return &PostService{
		posts:     posts,
		users:     users,
		follows:   follows,
		likes:     likes,
		postCache: postCache,
		counters:  counters,
	}
}

// Create publishes a new post.
func (s *PostService) Create(ctx context.Context, userID uint, req dto.CreatePostRequest) (*model.Post, error) {
	p := &model.Post{
		UserID:  userID,
		Title:   req.Title,
		Content: req.Content,
		Images:  model.StringSlice(req.Images),
		Tags:    model.StringSlice(req.Tags),
		Status:  model.PostActive,
	}
	if err := s.posts.Create(ctx, p); err != nil {
		return nil, response.Wrap(response.CodeInternal, "failed to create post", err)
	}
	return p, nil
}

// Update edits a post the caller owns.
func (s *PostService) Update(ctx context.Context, userID, postID uint, req dto.UpdatePostRequest) (*model.Post, error) {
	p, err := s.loadOwnedPost(ctx, userID, postID)
	if err != nil {
		return nil, err
	}
	if req.Title != nil {
		p.Title = *req.Title
	}
	if req.Content != nil {
		p.Content = *req.Content
	}
	if req.Images != nil {
		p.Images = model.StringSlice(req.Images)
	}
	if req.Tags != nil {
		p.Tags = model.StringSlice(req.Tags)
	}
	if err := s.posts.Update(ctx, p); err != nil {
		return nil, response.Wrap(response.CodeInternal, "failed to update post", err)
	}
	// Invalidate rather than rewrite the cache: on the next read the fresh row
	// is loaded, avoiding a stale-write race between concurrent update+read.
	_ = s.postCache.Invalidate(ctx, postID)
	return p, nil
}

// Delete soft-deletes a post the caller owns and drops it from cache.
func (s *PostService) Delete(ctx context.Context, userID, postID uint) error {
	if _, err := s.loadOwnedPost(ctx, userID, postID); err != nil {
		return err
	}
	if err := s.posts.SoftDelete(ctx, postID); err != nil {
		return response.Wrap(response.CodeInternal, "failed to delete post", err)
	}
	_ = s.postCache.Invalidate(ctx, postID)
	return nil
}

// GetDetail implements the Cache-Aside read path for a post detail page.
//
// Flow: read cache → on hit, deserialise and return; on a negative-cache hit,
// return not-found immediately (penetration guard); on a true miss, load from
// MySQL, populate the cache (or a tombstone if absent), and return. Live
// like/comment counts are always overlaid from the Redis counters so a cached
// post body never shows a stale count. `viewerID` (0 for anonymous) drives the
// per-user "liked" flag.
func (s *PostService) GetDetail(ctx context.Context, postID, viewerID uint) (*dto.PostResponse, error) {
	resp, err := s.readPostBody(ctx, postID)
	if err != nil {
		return nil, err
	}
	s.overlayCounts(ctx, postID, resp)
	resp.Liked = s.viewerLiked(ctx, postID, viewerID)
	return resp, nil
}

// readPostBody returns the cacheable part of a post response (everything except
// live counts and the viewer-specific liked flag).
func (s *PostService) readPostBody(ctx context.Context, postID uint) (*dto.PostResponse, error) {
	// 1. Try the cache.
	if raw, err := s.postCache.Get(ctx, postID); err == nil {
		var resp dto.PostResponse
		if json.Unmarshal(raw, &resp) == nil {
			return &resp, nil
		}
		// Corrupt cache entry — fall through to the DB and repopulate.
	} else if errors.Is(err, cache.ErrNotFoundCached) {
		// Negative-cache hit: known-absent, do not touch MySQL.
		return nil, response.New(response.CodePostNotFound, "post not found")
	} else if !errors.Is(err, redis.Nil) {
		logger.L().Warn("post cache read failed", zap.Uint("post_id", postID), zap.Error(err))
		// Redis is down — degrade gracefully to the DB.
	}

	// 2. Cache miss: load from MySQL.
	p, err := s.posts.GetByID(ctx, postID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			// Write a short-lived tombstone so repeated bad ids stop hitting
			// the DB (cache-penetration defence).
			_ = s.postCache.SetMissing(ctx, postID)
			return nil, response.New(response.CodePostNotFound, "post not found")
		}
		return nil, response.Wrap(response.CodeInternal, "failed to load post", err)
	}

	// Attach the author.
	if author, err := s.users.GetByID(ctx, p.UserID); err == nil {
		p.Author = author
	}
	resp := toPostResponse(p)

	// 3. Populate the cache for next time and seed the counters.
	_ = s.postCache.Set(ctx, postID, resp)
	_ = s.counters.SeedLikeCount(ctx, postID, p.LikeCount)
	_ = s.counters.SeedCommentCount(ctx, postID, p.CommentCount)
	return resp, nil
}

// overlayCounts replaces the (possibly stale) cached counts with the live Redis
// counters, seeding them from the response body if Redis has no value yet.
func (s *PostService) overlayCounts(ctx context.Context, postID uint, resp *dto.PostResponse) {
	if lc, ok, _ := s.counters.GetLikeCount(ctx, postID); ok {
		resp.LikeCount = lc
	} else {
		_ = s.counters.SeedLikeCount(ctx, postID, resp.LikeCount)
	}
	if cc, ok, _ := s.counters.GetCommentCount(ctx, postID); ok {
		resp.CommentCount = cc
	} else {
		_ = s.counters.SeedCommentCount(ctx, postID, resp.CommentCount)
	}
}

func (s *PostService) viewerLiked(ctx context.Context, postID, viewerID uint) bool {
	if viewerID == 0 {
		return false
	}
	liked, err := s.counters.HasLiked(ctx, postID, viewerID)
	if err == nil {
		return liked
	}
	// Redis unavailable — fall back to the durable record.
	ok, _ := s.likes.Exists(ctx, viewerID, postID)
	return ok
}

// GlobalFeed returns the newest-first global feed using cursor pagination.
func (s *PostService) GlobalFeed(ctx context.Context, cursor string, limit int, viewerID uint) (*dto.CursorPage[dto.PostResponse], error) {
	limit = clampLimit(limit)
	posts, err := s.posts.ListGlobal(ctx, decodeCursor(cursor), limit+1)
	if err != nil {
		return nil, response.Wrap(response.CodeInternal, "failed to load feed", err)
	}
	return s.buildFeedPage(ctx, posts, limit, viewerID)
}

// FollowingFeed returns posts authored by users the viewer follows.
func (s *PostService) FollowingFeed(ctx context.Context, viewerID uint, cursor string, limit int) (*dto.CursorPage[dto.PostResponse], error) {
	limit = clampLimit(limit)
	authorIDs, err := s.follows.FolloweeIDs(ctx, viewerID)
	if err != nil {
		return nil, response.Wrap(response.CodeInternal, "failed to load following list", err)
	}
	posts, err := s.posts.ListFollowing(ctx, authorIDs, decodeCursor(cursor), limit+1)
	if err != nil {
		return nil, response.Wrap(response.CodeInternal, "failed to load feed", err)
	}
	return s.buildFeedPage(ctx, posts, limit, viewerID)
}

// buildFeedPage assembles a cursor page: it fetched limit+1 rows so it can tell
// whether a further page exists, trims to limit, batch-loads authors (avoiding
// N+1), overlays live counts, and computes the next cursor.
func (s *PostService) buildFeedPage(ctx context.Context, posts []model.Post, limit int, viewerID uint) (*dto.CursorPage[dto.PostResponse], error) {
	hasMore := len(posts) > limit
	if hasMore {
		posts = posts[:limit]
	}

	// Batch-load authors.
	authorIDSet := make(map[uint]struct{}, len(posts))
	for i := range posts {
		authorIDSet[posts[i].UserID] = struct{}{}
	}
	authorIDs := make([]uint, 0, len(authorIDSet))
	for id := range authorIDSet {
		authorIDs = append(authorIDs, id)
	}
	authors, err := s.users.GetByIDs(ctx, authorIDs)
	if err != nil {
		return nil, response.Wrap(response.CodeInternal, "failed to load authors", err)
	}

	items := make([]dto.PostResponse, 0, len(posts))
	var lastID uint
	for i := range posts {
		p := &posts[i]
		p.Author = authors[p.UserID]
		resp := toPostResponse(p)
		s.overlayCounts(ctx, p.ID, resp)
		resp.Liked = s.viewerLiked(ctx, p.ID, viewerID)
		items = append(items, *resp)
		lastID = p.ID
	}

	next := ""
	if hasMore {
		next = encodeCursor(lastID)
	}
	return &dto.CursorPage[dto.PostResponse]{
		Items:      items,
		NextCursor: next,
		HasMore:    hasMore,
	}, nil
}

// loadOwnedPost fetches a post and asserts the caller owns it, returning the
// right AppError otherwise.
func (s *PostService) loadOwnedPost(ctx context.Context, userID, postID uint) (*model.Post, error) {
	p, err := s.posts.GetByID(ctx, postID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, response.New(response.CodePostNotFound, "post not found")
		}
		return nil, response.Wrap(response.CodeInternal, "failed to load post", err)
	}
	if p.UserID != userID {
		return nil, response.New(response.CodeForbidden, "you do not own this post")
	}
	return p, nil
}

func toPostResponse(p *model.Post) *dto.PostResponse {
	resp := &dto.PostResponse{
		ID:           p.ID,
		Title:        p.Title,
		Content:      p.Content,
		Images:       []string(p.Images),
		Tags:         []string(p.Tags),
		LikeCount:    p.LikeCount,
		CommentCount: p.CommentCount,
		CreatedAt:    p.CreatedAt,
		UpdatedAt:    p.UpdatedAt,
	}
	if resp.Images == nil {
		resp.Images = []string{}
	}
	if resp.Tags == nil {
		resp.Tags = []string{}
	}
	if p.Author != nil {
		ur := dto.NewUserResponse(p.Author)
		resp.Author = &ur
	}
	return resp
}
