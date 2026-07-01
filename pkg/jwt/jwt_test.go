package jwt

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newMgr() *Manager {
	return NewManager("secret", time.Minute, time.Hour, "content-hub-test")
}

func TestGenerateAndParse(t *testing.T) {
	mgr := newMgr()
	pair, err := mgr.Generate(42)
	require.NoError(t, err)
	assert.NotEmpty(t, pair.AccessToken)
	assert.NotEmpty(t, pair.RefreshToken)
	assert.Equal(t, int64(60), pair.ExpiresIn)

	claims, err := mgr.Parse(pair.AccessToken, AccessToken)
	require.NoError(t, err)
	assert.Equal(t, uint(42), claims.UserID)
	assert.Equal(t, AccessToken, claims.Type)
}

func TestParse_WrongType(t *testing.T) {
	mgr := newMgr()
	pair, _ := mgr.Generate(1)
	// An access token must be rejected when a refresh token is required.
	_, err := mgr.Parse(pair.AccessToken, RefreshToken)
	assert.ErrorIs(t, err, ErrWrongType)
}

func TestParse_TamperedSignature(t *testing.T) {
	mgr := newMgr()
	pair, _ := mgr.Generate(1)
	_, err := mgr.Parse(pair.AccessToken+"x", AccessToken)
	assert.ErrorIs(t, err, ErrInvalidToken)
}

func TestParse_WrongSecret(t *testing.T) {
	pair, _ := newMgr().Generate(1)
	other := NewManager("different-secret", time.Minute, time.Hour, "content-hub-test")
	_, err := other.Parse(pair.AccessToken, AccessToken)
	assert.ErrorIs(t, err, ErrInvalidToken)
}

func TestParse_Expired(t *testing.T) {
	mgr := NewManager("secret", -time.Minute, time.Hour, "content-hub-test") // already expired
	pair, _ := mgr.Generate(1)
	_, err := mgr.Parse(pair.AccessToken, AccessToken)
	assert.ErrorIs(t, err, ErrInvalidToken)
}
