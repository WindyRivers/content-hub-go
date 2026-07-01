package repository

import (
	"context"
	"errors"

	"github.com/WindyRivers/content-hub-go/internal/model"
	"gorm.io/gorm"
)

// PostRepository manages content persistence and the cursor-paginated feeds.
type PostRepository interface {
	Create(ctx context.Context, p *model.Post) error
	GetByID(ctx context.Context, id uint) (*model.Post, error)
	Update(ctx context.Context, p *model.Post) error
	SoftDelete(ctx context.Context, id uint) error
	// ListGlobal returns active posts ordered newest-first. cursor is the last
	// post id from the previous page (0 for the first page); limit rows are
	// fetched.
	ListGlobal(ctx context.Context, cursor uint, limit int) ([]model.Post, error)
	// ListFollowing is ListGlobal restricted to the given author ids.
	ListFollowing(ctx context.Context, authorIDs []uint, cursor uint, limit int) ([]model.Post, error)
	// SyncCounts flushes cached like/comment counts back to a post row.
	SyncCounts(ctx context.Context, postID uint, likeCount, commentCount int64) error
}

type postRepo struct {
	db *gorm.DB
}

func NewPostRepository(db *gorm.DB) PostRepository {
	return &postRepo{db: db}
}

func (r *postRepo) Create(ctx context.Context, p *model.Post) error {
	return r.db.WithContext(ctx).Create(p).Error
}

func (r *postRepo) GetByID(ctx context.Context, id uint) (*model.Post, error) {
	var p model.Post
	err := r.db.WithContext(ctx).
		Where("id = ? AND status = ?", id, model.PostActive).
		First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *postRepo) Update(ctx context.Context, p *model.Post) error {
	// Persist only the mutable content columns; counters are owned by the sync
	// job and must not be clobbered by an edit.
	return r.db.WithContext(ctx).Model(&model.Post{ID: p.ID}).
		Updates(map[string]interface{}{
			"title":   p.Title,
			"content": p.Content,
			"images":  p.Images,
			"tags":    p.Tags,
		}).Error
}

func (r *postRepo) SoftDelete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Model(&model.Post{}).
		Where("id = ?", id).
		Update("status", model.PostDeleted).Error
}

// ListGlobal implements keyset (cursor) pagination.
//
// Why not OFFSET? `... ORDER BY id DESC LIMIT n OFFSET m` forces MySQL to scan
// and discard m rows before returning n — cost grows linearly with the page
// number, so deep pages get progressively slower (the notorious "LIMIT 100000,
// 20" problem), and rows shifting between requests cause duplicates/skips.
// Keyset pagination instead says "give me the next n rows after this id"
// (`WHERE id < cursor ORDER BY id DESC LIMIT n`), which is an index range scan
// of constant cost regardless of depth and is stable under concurrent inserts.
// Because id is monotonically increasing, id order equals chronological order.
func (r *postRepo) ListGlobal(ctx context.Context, cursor uint, limit int) ([]model.Post, error) {
	q := r.db.WithContext(ctx).
		Where("status = ?", model.PostActive)
	if cursor > 0 {
		q = q.Where("id < ?", cursor)
	}
	var posts []model.Post
	err := q.Order("id DESC").Limit(limit).Find(&posts).Error
	return posts, err
}

func (r *postRepo) ListFollowing(ctx context.Context, authorIDs []uint, cursor uint, limit int) ([]model.Post, error) {
	if len(authorIDs) == 0 {
		return []model.Post{}, nil
	}
	q := r.db.WithContext(ctx).
		Where("status = ? AND user_id IN ?", model.PostActive, authorIDs)
	if cursor > 0 {
		q = q.Where("id < ?", cursor)
	}
	var posts []model.Post
	err := q.Order("id DESC").Limit(limit).Find(&posts).Error
	return posts, err
}

func (r *postRepo) SyncCounts(ctx context.Context, postID uint, likeCount, commentCount int64) error {
	return r.db.WithContext(ctx).Model(&model.Post{}).
		Where("id = ?", postID).
		Updates(map[string]interface{}{
			"like_count":    likeCount,
			"comment_count": commentCount,
		}).Error
}
