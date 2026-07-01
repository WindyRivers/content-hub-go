package repository

import (
	"context"

	"github.com/WindyRivers/content-hub-go/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LikeRepository manages the durable like records. Redis holds the live counter;
// this table is the authoritative membership set used for idempotency and to
// rebuild counters after a cache flush.
type LikeRepository interface {
	// Create inserts a like. The returned bool is true when a NEW row was
	// inserted and false when the like already existed (idempotent no-op).
	Create(ctx context.Context, userID, postID uint) (inserted bool, err error)
	// Delete removes a like. The returned bool is true when a row was actually
	// removed.
	Delete(ctx context.Context, userID, postID uint) (removed bool, err error)
	Exists(ctx context.Context, userID, postID uint) (bool, error)
	CountByPost(ctx context.Context, postID uint) (int64, error)
}

type likeRepo struct {
	db *gorm.DB
}

func NewLikeRepository(db *gorm.DB) LikeRepository {
	return &likeRepo{db: db}
}

// Create relies on the composite unique index (user_id, post_id) for
// idempotency: ON CONFLICT DO NOTHING turns a duplicate like into a no-op, and
// RowsAffected tells us whether this call was the one that actually inserted —
// which is what lets the service increment the counter exactly once even under
// 100 concurrent identical requests.
func (r *likeRepo) Create(ctx context.Context, userID, postID uint) (bool, error) {
	like := model.Like{UserID: userID, PostID: postID}
	res := r.db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(&like)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (r *likeRepo) Delete(ctx context.Context, userID, postID uint) (bool, error) {
	res := r.db.WithContext(ctx).
		Where("user_id = ? AND post_id = ?", userID, postID).
		Delete(&model.Like{})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (r *likeRepo) Exists(ctx context.Context, userID, postID uint) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&model.Like{}).
		Where("user_id = ? AND post_id = ?", userID, postID).
		Count(&count).Error
	return count > 0, err
}

func (r *likeRepo) CountByPost(ctx context.Context, postID uint) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&model.Like{}).
		Where("post_id = ?", postID).
		Count(&count).Error
	return count, err
}
