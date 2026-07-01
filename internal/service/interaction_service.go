package service

import (
	"context"
	"errors"

	"github.com/WindyRivers/content-hub-go/internal/cache"
	"github.com/WindyRivers/content-hub-go/internal/dto"
	"github.com/WindyRivers/content-hub-go/internal/model"
	"github.com/WindyRivers/content-hub-go/internal/repository"
	"github.com/WindyRivers/content-hub-go/pkg/response"
)

// InteractionService owns likes and comments.
type InteractionService struct {
	posts    repository.PostRepository
	likes    repository.LikeRepository
	comments repository.CommentRepository
	users    repository.UserRepository
	counters *cache.CounterCache
}

func NewInteractionService(
	posts repository.PostRepository,
	likes repository.LikeRepository,
	comments repository.CommentRepository,
	users repository.UserRepository,
	counters *cache.CounterCache,
) *InteractionService {
	return &InteractionService{
		posts:    posts,
		likes:    likes,
		comments: comments,
		users:    users,
		counters: counters,
	}
}

// Like registers a like idempotently and returns the live like count.
//
// Idempotency is enforced at the storage layer: LikeRepository.Create relies on
// the (user_id, post_id) unique index and reports whether THIS call inserted a
// new row. Only the winning insert bumps the Redis counter, so 100 concurrent
// identical like requests still yield exactly one increment — the DB unique
// index is the serialization point, not application logic.
func (s *InteractionService) Like(ctx context.Context, userID, postID uint) (int64, error) {
	post, err := s.getActivePost(ctx, postID)
	if err != nil {
		return 0, err
	}
	// Seed the live counter from the post's denormalized like_count BEFORE any
	// increment. This baseline excludes the row we are about to insert (and any
	// other in-flight, un-flushed deltas already reflected in Redis, since SetNX
	// is a no-op when the key exists). Seeding from a live COUNT(*) of the likes
	// table would instead include the just-inserted row and double-count against
	// the INCR below.
	_ = s.counters.SeedLikeCount(ctx, postID, post.LikeCount)

	inserted, err := s.likes.Create(ctx, userID, postID)
	if err != nil {
		return 0, response.Wrap(response.CodeInternal, "failed to like post", err)
	}
	if !inserted {
		// Already liked — return the current count without double-incrementing.
		return s.currentLikeCount(ctx, post)
	}
	_ = s.counters.MarkLiked(ctx, postID, userID)
	count, err := s.counters.IncrLike(ctx, postID)
	if err != nil {
		return s.currentLikeCount(ctx, post)
	}
	return count, nil
}

// Unlike removes a like idempotently and returns the live like count.
func (s *InteractionService) Unlike(ctx context.Context, userID, postID uint) (int64, error) {
	post, err := s.getActivePost(ctx, postID)
	if err != nil {
		return 0, err
	}
	// Seed baseline before decrementing, for the same reason as Like.
	_ = s.counters.SeedLikeCount(ctx, postID, post.LikeCount)

	removed, err := s.likes.Delete(ctx, userID, postID)
	if err != nil {
		return 0, response.Wrap(response.CodeInternal, "failed to unlike post", err)
	}
	if !removed {
		return s.currentLikeCount(ctx, post)
	}
	_ = s.counters.MarkUnliked(ctx, postID, userID)
	count, err := s.counters.DecrLike(ctx, postID)
	if err != nil {
		return s.currentLikeCount(ctx, post)
	}
	return count, nil
}

// currentLikeCount reads the live counter, lazily seeding it from the post's
// denormalized like_count on a cache miss so callers always get a correct number
// without a live COUNT(*).
func (s *InteractionService) currentLikeCount(ctx context.Context, post *model.Post) (int64, error) {
	if c, ok, _ := s.counters.GetLikeCount(ctx, post.ID); ok {
		return c, nil
	}
	_ = s.counters.SeedLikeCount(ctx, post.ID, post.LikeCount)
	return post.LikeCount, nil
}

// Comment adds a comment or a reply and returns it. Replies are validated to a
// single level: the parent must exist, belong to the same post, and itself be a
// top-level comment (no reply-to-a-reply).
func (s *InteractionService) Comment(ctx context.Context, userID, postID uint, req dto.CreateCommentRequest) (*dto.CommentResponse, error) {
	post, err := s.getActivePost(ctx, postID)
	if err != nil {
		return nil, err
	}
	// Seed the comment counter baseline before incrementing, mirroring likes.
	_ = s.counters.SeedCommentCount(ctx, postID, post.CommentCount)
	if req.ParentID != nil {
		parent, err := s.comments.GetByID(ctx, *req.ParentID)
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return nil, response.New(response.CodeCommentNotFound, "parent comment not found")
			}
			return nil, response.Wrap(response.CodeInternal, "failed to load parent comment", err)
		}
		if parent.PostID != postID {
			return nil, response.New(response.CodeBadRequest, "parent comment belongs to another post")
		}
		if parent.ParentID != nil {
			return nil, response.New(response.CodeBadRequest, "replies are limited to two levels")
		}
	}

	c := &model.Comment{
		PostID:   postID,
		UserID:   userID,
		ParentID: req.ParentID,
		Content:  req.Content,
	}
	if err := s.comments.Create(ctx, c); err != nil {
		return nil, response.Wrap(response.CodeInternal, "failed to create comment", err)
	}
	_, _ = s.counters.IncrComment(ctx, postID)

	if author, err := s.users.GetByID(ctx, userID); err == nil {
		c.Author = author
	}
	return toCommentResponse(c), nil
}

// ListComments returns top-level comments (cursor paginated) with their replies
// nested underneath. Replies are batch-loaded for the whole page to avoid an
// N+1 query per top-level comment.
func (s *InteractionService) ListComments(ctx context.Context, postID uint, cursor string, limit int) (*dto.CursorPage[dto.CommentResponse], error) {
	limit = clampLimit(limit)
	tops, err := s.comments.ListByPost(ctx, postID, decodeCursor(cursor), limit+1)
	if err != nil {
		return nil, response.Wrap(response.CodeInternal, "failed to load comments", err)
	}
	hasMore := len(tops) > limit
	if hasMore {
		tops = tops[:limit]
	}

	parentIDs := make([]uint, len(tops))
	for i := range tops {
		parentIDs[i] = tops[i].ID
	}
	replies, err := s.comments.ListReplies(ctx, parentIDs)
	if err != nil {
		return nil, response.Wrap(response.CodeInternal, "failed to load replies", err)
	}

	// Collect all author ids across tops and replies for a single batch load.
	authorIDSet := make(map[uint]struct{})
	for i := range tops {
		authorIDSet[tops[i].UserID] = struct{}{}
	}
	for i := range replies {
		authorIDSet[replies[i].UserID] = struct{}{}
	}
	authorIDs := make([]uint, 0, len(authorIDSet))
	for id := range authorIDSet {
		authorIDs = append(authorIDs, id)
	}
	authors, err := s.users.GetByIDs(ctx, authorIDs)
	if err != nil {
		return nil, response.Wrap(response.CodeInternal, "failed to load comment authors", err)
	}

	repliesByParent := make(map[uint][]dto.CommentResponse)
	for i := range replies {
		r := &replies[i]
		r.Author = authors[r.UserID]
		repliesByParent[*r.ParentID] = append(repliesByParent[*r.ParentID], *toCommentResponse(r))
	}

	items := make([]dto.CommentResponse, 0, len(tops))
	var lastID uint
	for i := range tops {
		t := &tops[i]
		t.Author = authors[t.UserID]
		resp := toCommentResponse(t)
		resp.Replies = repliesByParent[t.ID]
		items = append(items, *resp)
		lastID = t.ID
	}

	next := ""
	if hasMore {
		next = encodeCursor(lastID)
	}
	return &dto.CursorPage[dto.CommentResponse]{Items: items, NextCursor: next, HasMore: hasMore}, nil
}

// getActivePost loads an active post or returns the appropriate AppError.
func (s *InteractionService) getActivePost(ctx context.Context, postID uint) (*model.Post, error) {
	p, err := s.posts.GetByID(ctx, postID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, response.New(response.CodePostNotFound, "post not found")
		}
		return nil, response.Wrap(response.CodeInternal, "failed to load post", err)
	}
	return p, nil
}

func toCommentResponse(c *model.Comment) *dto.CommentResponse {
	resp := &dto.CommentResponse{
		ID:        c.ID,
		PostID:    c.PostID,
		ParentID:  c.ParentID,
		Content:   c.Content,
		CreatedAt: c.CreatedAt,
	}
	if c.Author != nil {
		ur := dto.NewUserResponse(c.Author)
		resp.Author = &ur
	}
	return resp
}
