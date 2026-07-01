package service

import (
	"context"
	"testing"
	"time"

	"github.com/WindyRivers/content-hub-go/internal/dto"
	"github.com/WindyRivers/content-hub-go/pkg/jwt"
	"github.com/WindyRivers/content-hub-go/pkg/response"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestJWT() *jwt.Manager {
	return jwt.NewManager("test-secret", 15*time.Minute, 168*time.Hour, "content-hub-test")
}

func newUserService() (*UserService, *userRepoMock, *followRepoMock) {
	users := newUserRepoMock()
	follows := newFollowRepoMock()
	return NewUserService(users, follows, newTestJWT()), users, follows
}

func TestRegister_Success(t *testing.T) {
	svc, users, _ := newUserService()

	u, err := svc.Register(context.Background(), dto.RegisterRequest{
		Username: "alice", Email: "alice@example.com", Password: "secret123",
	})
	require.NoError(t, err)
	assert.NotZero(t, u.ID)
	// Password must be stored hashed, never in plaintext.
	assert.NotEqual(t, "secret123", u.PasswordHash)
	assert.NotEmpty(t, u.PasswordHash)

	stored, err := users.GetByID(context.Background(), u.ID)
	require.NoError(t, err)
	assert.Equal(t, "alice", stored.Username)
}

func TestRegister_DuplicateRejected(t *testing.T) {
	svc, _, _ := newUserService()
	ctx := context.Background()
	_, err := svc.Register(ctx, dto.RegisterRequest{Username: "bob", Email: "bob@example.com", Password: "secret123"})
	require.NoError(t, err)

	_, err = svc.Register(ctx, dto.RegisterRequest{Username: "bob", Email: "other@example.com", Password: "secret123"})
	require.Error(t, err)
	assert.Equal(t, response.CodeUserExists, response.AsAppError(err).Code)
}

func TestLogin_Success(t *testing.T) {
	svc, _, _ := newUserService()
	ctx := context.Background()
	_, err := svc.Register(ctx, dto.RegisterRequest{Username: "carol", Email: "carol@example.com", Password: "hunter2!"})
	require.NoError(t, err)

	// Login works by username...
	pair, user, err := svc.Login(ctx, dto.LoginRequest{Account: "carol", Password: "hunter2!"})
	require.NoError(t, err)
	assert.NotEmpty(t, pair.AccessToken)
	assert.NotEmpty(t, pair.RefreshToken)
	assert.Equal(t, "carol", user.Username)

	// ...and by email.
	_, _, err = svc.Login(ctx, dto.LoginRequest{Account: "carol@example.com", Password: "hunter2!"})
	require.NoError(t, err)
}

func TestLogin_WrongPassword(t *testing.T) {
	svc, _, _ := newUserService()
	ctx := context.Background()
	_, err := svc.Register(ctx, dto.RegisterRequest{Username: "dave", Email: "dave@example.com", Password: "correct-horse"})
	require.NoError(t, err)

	_, _, err = svc.Login(ctx, dto.LoginRequest{Account: "dave", Password: "wrong"})
	require.Error(t, err)
	assert.Equal(t, response.CodeInvalidCred, response.AsAppError(err).Code)
}

func TestLogin_UnknownAccountLooksLikeWrongPassword(t *testing.T) {
	svc, _, _ := newUserService()
	// Same error for missing account as for wrong password (no user enumeration).
	_, _, err := svc.Login(context.Background(), dto.LoginRequest{Account: "ghost", Password: "whatever"})
	require.Error(t, err)
	assert.Equal(t, response.CodeInvalidCred, response.AsAppError(err).Code)
}

func TestRefresh_RoundTrip(t *testing.T) {
	svc, _, _ := newUserService()
	ctx := context.Background()
	_, err := svc.Register(ctx, dto.RegisterRequest{Username: "erin", Email: "erin@example.com", Password: "password1"})
	require.NoError(t, err)
	pair, _, err := svc.Login(ctx, dto.LoginRequest{Account: "erin", Password: "password1"})
	require.NoError(t, err)

	newPair, err := svc.Refresh(ctx, pair.RefreshToken)
	require.NoError(t, err)
	assert.NotEmpty(t, newPair.AccessToken)

	// An access token must not be accepted where a refresh token is required.
	_, err = svc.Refresh(ctx, pair.AccessToken)
	assert.Error(t, err)
}

func TestFollow_And_Unfollow(t *testing.T) {
	svc, users, _ := newUserService()
	ctx := context.Background()
	alice := users.seed(mockUser("alice"))
	bob := users.seed(mockUser("bob"))

	require.NoError(t, svc.Follow(ctx, alice.ID, bob.ID))
	following, err := svc.IsFollowing(ctx, alice.ID, bob.ID)
	require.NoError(t, err)
	assert.True(t, following)

	require.NoError(t, svc.Unfollow(ctx, alice.ID, bob.ID))
	following, err = svc.IsFollowing(ctx, alice.ID, bob.ID)
	require.NoError(t, err)
	assert.False(t, following)
}

func TestFollow_SelfRejected(t *testing.T) {
	svc, users, _ := newUserService()
	alice := users.seed(mockUser("alice"))
	err := svc.Follow(context.Background(), alice.ID, alice.ID)
	require.Error(t, err)
	assert.Equal(t, response.CodeSelfFollow, response.AsAppError(err).Code)
}

func TestFollow_MissingTarget(t *testing.T) {
	svc, users, _ := newUserService()
	alice := users.seed(mockUser("alice"))
	err := svc.Follow(context.Background(), alice.ID, 9999)
	require.Error(t, err)
	assert.Equal(t, response.CodeNotFound, response.AsAppError(err).Code)
}

func TestUpdateProfile(t *testing.T) {
	svc, users, _ := newUserService()
	alice := users.seed(mockUser("alice"))
	bio := "hello world"
	u, err := svc.UpdateProfile(context.Background(), alice.ID, dto.UpdateProfileRequest{Bio: &bio})
	require.NoError(t, err)
	assert.Equal(t, "hello world", u.Bio)
}
