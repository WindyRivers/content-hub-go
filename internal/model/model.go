// Package model holds the GORM data models. Each struct maps to a MySQL table;
// struct tags describe columns, indexes and constraints that GORM's AutoMigrate
// turns into DDL. Keeping models free of business logic keeps the persistence
// layer thin and testable.
package model

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"time"
)

// StringSlice is stored as a JSON column in MySQL. It lets a post carry an
// arbitrary list of image URLs or tags without a join table, which is fine for
// small, read-mostly lists. GORM calls Value on write and Scan on read.
type StringSlice []string

// Value implements driver.Valuer: serialise to JSON for storage.
func (s StringSlice) Value() (driver.Value, error) {
	if s == nil {
		return "[]", nil
	}
	return json.Marshal(s)
}

// Scan implements sql.Scanner: deserialise the JSON column back into a slice.
func (s *StringSlice) Scan(value interface{}) error {
	if value == nil {
		*s = StringSlice{}
		return nil
	}
	var bytes []byte
	switch v := value.(type) {
	case []byte:
		bytes = v
	case string:
		bytes = []byte(v)
	default:
		return errors.New("unsupported type for StringSlice")
	}
	if len(bytes) == 0 {
		*s = StringSlice{}
		return nil
	}
	return json.Unmarshal(bytes, s)
}

// PostStatus is a soft-delete/visibility flag. Posts are never hard-deleted so
// counters and audit trails stay intact.
type PostStatus string

const (
	PostActive  PostStatus = "active"
	PostDeleted PostStatus = "deleted"
)

// User is a registered account. The password is only ever stored as a bcrypt
// hash; the plaintext never touches the database.
type User struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Username     string    `gorm:"type:varchar(64);uniqueIndex;not null" json:"username"`
	Email        string    `gorm:"type:varchar(128);uniqueIndex;not null" json:"email"`
	PasswordHash string    `gorm:"type:varchar(255);not null" json:"-"`
	AvatarURL    string    `gorm:"type:varchar(512)" json:"avatar_url"`
	Bio          string    `gorm:"type:varchar(512)" json:"bio"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Follow is a directed edge: FollowerID follows FolloweeID. The composite unique
// index enforces that a follow relationship is recorded at most once and makes
// "am I following X" and "who do I follow" lookups index-only.
type Follow struct {
	FollowerID uint      `gorm:"primaryKey;autoIncrement:false;uniqueIndex:uniq_follow,priority:1" json:"follower_id"`
	FolloweeID uint      `gorm:"primaryKey;autoIncrement:false;uniqueIndex:uniq_follow,priority:2;index" json:"followee_id"`
	CreatedAt  time.Time `json:"created_at"`
}

// Post is a piece of content. like_count and comment_count are denormalised
// counters: they are the source of truth in Redis on the hot path and are
// periodically flushed here so the numbers survive a cache flush/restart.
type Post struct {
	ID           uint        `gorm:"primaryKey" json:"id"`
	UserID       uint        `gorm:"index;not null" json:"user_id"`
	Title        string      `gorm:"type:varchar(255);not null" json:"title"`
	Content      string      `gorm:"type:text" json:"content"`
	Images       StringSlice `gorm:"type:json" json:"images"`
	Tags         StringSlice `gorm:"type:json" json:"tags"`
	LikeCount    int64       `gorm:"not null;default:0" json:"like_count"`
	CommentCount int64       `gorm:"not null;default:0" json:"comment_count"`
	Status       PostStatus  `gorm:"type:varchar(16);not null;default:'active';index" json:"status"`
	CreatedAt    time.Time   `json:"created_at"`
	UpdatedAt    time.Time   `json:"updated_at"`

	// Author is populated for detail/feed responses; it is not a stored column.
	Author *User `gorm:"foreignKey:UserID" json:"author,omitempty"`
}

// Like records that UserID liked PostID. The composite unique index is the
// idempotency guard: a duplicate like is a unique-constraint violation, so we
// never double-count even under concurrent requests.
type Like struct {
	UserID    uint      `gorm:"primaryKey;autoIncrement:false;uniqueIndex:uniq_like,priority:1" json:"user_id"`
	PostID    uint      `gorm:"primaryKey;autoIncrement:false;uniqueIndex:uniq_like,priority:2;index" json:"post_id"`
	CreatedAt time.Time `json:"created_at"`
}

// Comment supports two levels: top-level comments have a nil ParentID, replies
// point at the top-level comment they answer. Deeper nesting is intentionally
// not supported to keep the read model simple.
type Comment struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	PostID    uint      `gorm:"index:idx_post_created,priority:1;not null" json:"post_id"`
	UserID    uint      `gorm:"index;not null" json:"user_id"`
	ParentID  *uint     `gorm:"index" json:"parent_id,omitempty"`
	Content   string    `gorm:"type:varchar(1000);not null" json:"content"`
	CreatedAt time.Time `gorm:"index:idx_post_created,priority:2" json:"created_at"`

	Author *User `gorm:"foreignKey:UserID" json:"author,omitempty"`
}

// AllModels lists every model for AutoMigrate.
func AllModels() []interface{} {
	return []interface{}{
		&User{},
		&Follow{},
		&Post{},
		&Like{},
		&Comment{},
	}
}
