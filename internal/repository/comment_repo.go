package repository

import (
	"context"
	"errors"

	"github.com/WindyRivers/content-hub-go/internal/model"
	"gorm.io/gorm"
)

// CommentRepository manages comments and replies.
type CommentRepository interface {
	Create(ctx context.Context, c *model.Comment) error
	GetByID(ctx context.Context, id uint) (*model.Comment, error)
	// ListByPost returns top-level comments for a post, newest-first, cursor
	// paginated on comment id.
	ListByPost(ctx context.Context, postID uint, cursor uint, limit int) ([]model.Comment, error)
	// ListReplies returns replies to a set of parent comment ids, oldest-first.
	ListReplies(ctx context.Context, parentIDs []uint) ([]model.Comment, error)
	CountByPost(ctx context.Context, postID uint) (int64, error)
}

type commentRepo struct {
	db *gorm.DB
}

func NewCommentRepository(db *gorm.DB) CommentRepository {
	return &commentRepo{db: db}
}

func (r *commentRepo) Create(ctx context.Context, c *model.Comment) error {
	return r.db.WithContext(ctx).Create(c).Error
}

func (r *commentRepo) GetByID(ctx context.Context, id uint) (*model.Comment, error) {
	var c model.Comment
	err := r.db.WithContext(ctx).First(&c, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *commentRepo) ListByPost(ctx context.Context, postID uint, cursor uint, limit int) ([]model.Comment, error) {
	q := r.db.WithContext(ctx).
		Where("post_id = ? AND parent_id IS NULL", postID)
	if cursor > 0 {
		q = q.Where("id < ?", cursor)
	}
	var comments []model.Comment
	err := q.Order("id DESC").Limit(limit).Find(&comments).Error
	return comments, err
}

func (r *commentRepo) ListReplies(ctx context.Context, parentIDs []uint) ([]model.Comment, error) {
	if len(parentIDs) == 0 {
		return []model.Comment{}, nil
	}
	var replies []model.Comment
	err := r.db.WithContext(ctx).
		Where("parent_id IN ?", parentIDs).
		Order("id ASC").
		Find(&replies).Error
	return replies, err
}

func (r *commentRepo) CountByPost(ctx context.Context, postID uint) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&model.Comment{}).
		Where("post_id = ?", postID).
		Count(&count).Error
	return count, err
}
