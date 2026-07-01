// Package dto defines the request and response payloads exchanged over HTTP.
// Keeping them separate from GORM models means the wire format is decoupled
// from the storage schema, and Gin's binding tags drive input validation.
package dto

import (
	"time"

	"github.com/WindyRivers/content-hub-go/internal/model"
)

// ---- User ----

type RegisterRequest struct {
	Username string `json:"username" binding:"required,min=3,max=32,alphanum"`
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required,min=6,max=72"`
}

type LoginRequest struct {
	// Account may be either the username or the email.
	Account  string `json:"account" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required"`
}

type UpdateProfileRequest struct {
	AvatarURL *string `json:"avatar_url" binding:"omitempty,url,max=512"`
	Bio       *string `json:"bio" binding:"omitempty,max=512"`
}

type UserResponse struct {
	ID        uint      `json:"id"`
	Username  string    `json:"username"`
	Email     string    `json:"email"`
	AvatarURL string    `json:"avatar_url"`
	Bio       string    `json:"bio"`
	CreatedAt time.Time `json:"created_at"`
}

func NewUserResponse(u *model.User) UserResponse {
	return UserResponse{
		ID:        u.ID,
		Username:  u.Username,
		Email:     u.Email,
		AvatarURL: u.AvatarURL,
		Bio:       u.Bio,
		CreatedAt: u.CreatedAt,
	}
}

// ---- Post ----

type CreatePostRequest struct {
	Title   string   `json:"title" binding:"required,min=1,max=255"`
	Content string   `json:"content" binding:"required,max=20000"`
	Images  []string `json:"images" binding:"omitempty,max=9,dive,url"`
	Tags    []string `json:"tags" binding:"omitempty,max=10,dive,max=32"`
}

type UpdatePostRequest struct {
	Title   *string  `json:"title" binding:"omitempty,min=1,max=255"`
	Content *string  `json:"content" binding:"omitempty,max=20000"`
	Images  []string `json:"images" binding:"omitempty,max=9,dive,url"`
	Tags    []string `json:"tags" binding:"omitempty,max=10,dive,max=32"`
}

type PostResponse struct {
	ID           uint          `json:"id"`
	Title        string        `json:"title"`
	Content      string        `json:"content"`
	Images       []string      `json:"images"`
	Tags         []string      `json:"tags"`
	LikeCount    int64         `json:"like_count"`
	CommentCount int64         `json:"comment_count"`
	Liked        bool          `json:"liked"` // whether the requesting user liked it
	Author       *UserResponse `json:"author,omitempty"`
	CreatedAt    time.Time     `json:"created_at"`
	UpdatedAt    time.Time     `json:"updated_at"`
}

// CursorPage is the generic cursor-paginated envelope. NextCursor is empty when
// there are no more results.
type CursorPage[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor"`
	HasMore    bool   `json:"has_more"`
}

// ---- Comment ----

type CreateCommentRequest struct {
	Content  string `json:"content" binding:"required,min=1,max=1000"`
	ParentID *uint  `json:"parent_id" binding:"omitempty"`
}

type CommentResponse struct {
	ID        uint              `json:"id"`
	PostID    uint              `json:"post_id"`
	ParentID  *uint             `json:"parent_id,omitempty"`
	Content   string            `json:"content"`
	Author    *UserResponse     `json:"author,omitempty"`
	Replies   []CommentResponse `json:"replies,omitempty"` // one level of replies, nil for replies themselves
	CreatedAt time.Time         `json:"created_at"`
}
