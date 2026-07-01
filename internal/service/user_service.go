package service

import (
	"context"
	"errors"

	"github.com/WindyRivers/content-hub-go/internal/dto"
	"github.com/WindyRivers/content-hub-go/internal/model"
	"github.com/WindyRivers/content-hub-go/internal/repository"
	"github.com/WindyRivers/content-hub-go/pkg/hash"
	"github.com/WindyRivers/content-hub-go/pkg/jwt"
	"github.com/WindyRivers/content-hub-go/pkg/response"
)

// UserService holds the user/auth/follow business logic. It depends only on
// repository interfaces and the JWT manager, so it is fully unit-testable with
// mocks and never touches Gin or *gorm.DB directly.
type UserService struct {
	users   repository.UserRepository
	follows repository.FollowRepository
	jwt     *jwt.Manager
}

func NewUserService(users repository.UserRepository, follows repository.FollowRepository, jwtMgr *jwt.Manager) *UserService {
	return &UserService{users: users, follows: follows, jwt: jwtMgr}
}

// Register creates a new account. It hashes the password with bcrypt and relies
// on both a pre-check and the DB unique index to reject duplicate
// usernames/emails (the index is the real guard against the check-then-insert
// race).
func (s *UserService) Register(ctx context.Context, req dto.RegisterRequest) (*model.User, error) {
	exists, err := s.users.ExistsByUsernameOrEmail(ctx, req.Username, req.Email)
	if err != nil {
		return nil, response.Wrap(response.CodeInternal, "failed to check user", err)
	}
	if exists {
		return nil, response.New(response.CodeUserExists, "username or email already registered")
	}

	hashed, err := hash.Password(req.Password)
	if err != nil {
		return nil, response.Wrap(response.CodeInternal, "failed to hash password", err)
	}

	u := &model.User{
		Username:     req.Username,
		Email:        req.Email,
		PasswordHash: hashed,
	}
	if err := s.users.Create(ctx, u); err != nil {
		return nil, response.Wrap(response.CodeUserExists, "username or email already registered", err)
	}
	return u, nil
}

// Login verifies credentials and returns a fresh token pair. The same generic
// error is returned whether the account is missing or the password is wrong, so
// an attacker cannot enumerate valid accounts.
func (s *UserService) Login(ctx context.Context, req dto.LoginRequest) (*jwt.TokenPair, *model.User, error) {
	u, err := s.users.GetByAccount(ctx, req.Account)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, nil, response.New(response.CodeInvalidCred, "invalid account or password")
		}
		return nil, nil, response.Wrap(response.CodeInternal, "failed to load user", err)
	}
	if !hash.Verify(u.PasswordHash, req.Password) {
		return nil, nil, response.New(response.CodeInvalidCred, "invalid account or password")
	}
	pair, err := s.jwt.Generate(u.ID)
	if err != nil {
		return nil, nil, response.Wrap(response.CodeInternal, "failed to issue token", err)
	}
	return pair, u, nil
}

// Refresh exchanges a valid refresh token for a new token pair (rotation).
func (s *UserService) Refresh(ctx context.Context, refreshToken string) (*jwt.TokenPair, error) {
	claims, err := s.jwt.Parse(refreshToken, jwt.RefreshToken)
	if err != nil {
		return nil, response.New(response.CodeTokenInvalid, "invalid refresh token")
	}
	// Ensure the user still exists before minting new tokens.
	if _, err := s.users.GetByID(ctx, claims.UserID); err != nil {
		return nil, response.New(response.CodeTokenInvalid, "invalid refresh token")
	}
	pair, err := s.jwt.Generate(claims.UserID)
	if err != nil {
		return nil, response.Wrap(response.CodeInternal, "failed to issue token", err)
	}
	return pair, nil
}

// GetByID returns a user or a not-found AppError.
func (s *UserService) GetByID(ctx context.Context, id uint) (*model.User, error) {
	u, err := s.users.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, response.New(response.CodeNotFound, "user not found")
		}
		return nil, response.Wrap(response.CodeInternal, "failed to load user", err)
	}
	return u, nil
}

// UpdateProfile patches the mutable profile fields.
func (s *UserService) UpdateProfile(ctx context.Context, userID uint, req dto.UpdateProfileRequest) (*model.User, error) {
	u, err := s.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if req.AvatarURL != nil {
		u.AvatarURL = *req.AvatarURL
	}
	if req.Bio != nil {
		u.Bio = *req.Bio
	}
	if err := s.users.Update(ctx, u); err != nil {
		return nil, response.Wrap(response.CodeInternal, "failed to update profile", err)
	}
	return u, nil
}

// Follow makes followerID follow followeeID. Following yourself is rejected, and
// the target must exist.
func (s *UserService) Follow(ctx context.Context, followerID, followeeID uint) error {
	if followerID == followeeID {
		return response.New(response.CodeSelfFollow, "cannot follow yourself")
	}
	if _, err := s.users.GetByID(ctx, followeeID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return response.New(response.CodeNotFound, "user to follow not found")
		}
		return response.Wrap(response.CodeInternal, "failed to load user", err)
	}
	if err := s.follows.Follow(ctx, followerID, followeeID); err != nil {
		return response.Wrap(response.CodeInternal, "failed to follow", err)
	}
	return nil
}

// Unfollow removes the follow edge (idempotent).
func (s *UserService) Unfollow(ctx context.Context, followerID, followeeID uint) error {
	if err := s.follows.Unfollow(ctx, followerID, followeeID); err != nil {
		return response.Wrap(response.CodeInternal, "failed to unfollow", err)
	}
	return nil
}

// IsFollowing reports whether followerID follows followeeID.
func (s *UserService) IsFollowing(ctx context.Context, followerID, followeeID uint) (bool, error) {
	ok, err := s.follows.IsFollowing(ctx, followerID, followeeID)
	if err != nil {
		return false, response.Wrap(response.CodeInternal, "failed to check follow", err)
	}
	return ok, nil
}
