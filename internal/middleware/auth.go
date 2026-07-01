package middleware

import (
	"strings"

	"github.com/WindyRivers/content-hub-go/pkg/jwt"
	"github.com/WindyRivers/content-hub-go/pkg/response"
	"github.com/gin-gonic/gin"
)

const contextUserID = "userID"

// Auth returns middleware that requires a valid access token. On success the
// authenticated user id is stored in the Gin context for handlers to read via
// CurrentUserID.
func Auth(jwtMgr *jwt.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid, ok := parseBearer(c, jwtMgr)
		if !ok {
			response.Fail(c, response.CodeUnauthorized, "authentication required")
			c.Abort()
			return
		}
		c.Set(contextUserID, uid)
		c.Next()
	}
}

// OptionalAuth attaches the user id when a valid token is present but never
// blocks the request. Used on public read endpoints (feeds, post detail) so they
// can personalise the "liked" flag for logged-in callers while staying open to
// anonymous readers.
func OptionalAuth(jwtMgr *jwt.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		if uid, ok := parseBearer(c, jwtMgr); ok {
			c.Set(contextUserID, uid)
		}
		c.Next()
	}
}

func parseBearer(c *gin.Context, jwtMgr *jwt.Manager) (uint, bool) {
	header := c.GetHeader("Authorization")
	if header == "" {
		return 0, false
	}
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return 0, false
	}
	claims, err := jwtMgr.Parse(parts[1], jwt.AccessToken)
	if err != nil {
		return 0, false
	}
	return claims.UserID, true
}

// CurrentUserID returns the authenticated user id, or 0 if the request is
// anonymous (only possible under OptionalAuth).
func CurrentUserID(c *gin.Context) uint {
	if v, ok := c.Get(contextUserID); ok {
		if id, ok := v.(uint); ok {
			return id
		}
	}
	return 0
}
