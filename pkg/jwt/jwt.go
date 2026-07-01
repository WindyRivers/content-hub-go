// Package jwt issues and verifies JSON Web Tokens for stateless authentication.
// Two token types are used: a short-lived access token carried on every request
// and a long-lived refresh token used only to mint new access tokens. Keeping
// access tokens short limits the damage window if one leaks; the refresh token
// lets clients stay logged in without re-entering credentials.
package jwt

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// TokenType distinguishes access from refresh tokens so a refresh token can
// never be replayed as an access token and vice versa.
type TokenType string

const (
	AccessToken  TokenType = "access"
	RefreshToken TokenType = "refresh"
)

var (
	ErrInvalidToken = errors.New("invalid token")
	ErrWrongType    = errors.New("wrong token type")
)

// Claims is the custom JWT payload. It embeds RegisteredClaims for standard
// fields (exp, iat, iss) and adds the user id and token type.
type Claims struct {
	UserID uint      `json:"uid"`
	Type   TokenType `json:"typ"`
	jwt.RegisteredClaims
}

// Manager creates and validates tokens with a fixed secret and TTLs.
type Manager struct {
	secret     []byte
	accessTTL  time.Duration
	refreshTTL time.Duration
	issuer     string
}

func NewManager(secret string, accessTTL, refreshTTL time.Duration, issuer string) *Manager {
	return &Manager{
		secret:     []byte(secret),
		accessTTL:  accessTTL,
		refreshTTL: refreshTTL,
		issuer:     issuer,
	}
}

// TokenPair is returned on login and refresh.
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"` // access token lifetime in seconds
}

// Generate mints a fresh access+refresh pair for the given user.
func (m *Manager) Generate(userID uint) (*TokenPair, error) {
	access, err := m.signToken(userID, AccessToken, m.accessTTL)
	if err != nil {
		return nil, err
	}
	refresh, err := m.signToken(userID, RefreshToken, m.refreshTTL)
	if err != nil {
		return nil, err
	}
	return &TokenPair{
		AccessToken:  access,
		RefreshToken: refresh,
		ExpiresIn:    int64(m.accessTTL.Seconds()),
	}, nil
}

func (m *Manager) signToken(userID uint, typ TokenType, ttl time.Duration) (string, error) {
	now := time.Now()
	claims := Claims{
		UserID: userID,
		Type:   typ,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    m.issuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.secret)
}

// Parse validates the token signature and expiry and enforces the algorithm to
// prevent the classic "alg=none" / algorithm-confusion attack.
func (m *Manager) Parse(tokenStr string, want TokenType) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrInvalidToken
		}
		return m.secret, nil
	})
	if err != nil || !token.Valid {
		return nil, ErrInvalidToken
	}
	if claims.Type != want {
		return nil, ErrWrongType
	}
	return claims, nil
}
