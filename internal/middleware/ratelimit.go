package middleware

import (
	"github.com/WindyRivers/content-hub-go/pkg/logger"
	"github.com/WindyRivers/content-hub-go/pkg/ratelimit"
	"github.com/WindyRivers/content-hub-go/pkg/response"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// KeyFunc derives the rate-limit bucket key for a request. Different endpoints
// bucket by different identities (client IP for login, user id for authoring).
type KeyFunc func(c *gin.Context) string

// RateLimit returns middleware enforcing the given limiter, keyed by keyFn. The
// prefix namespaces buckets so the login and post limiters never collide. If
// Redis errors, the limiter fails open (allows the request) so a Redis blip does
// not take the whole API down — availability is preferred over strict limiting
// for this class of protection.
func RateLimit(limiter *ratelimit.Limiter, prefix string, keyFn KeyFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := "rl:" + prefix + ":" + keyFn(c)
		res, err := limiter.Allow(c.Request.Context(), key)
		if err != nil {
			logger.L().Warn("rate limiter error, failing open", zap.Error(err))
			c.Next()
			return
		}
		if !res.Allowed {
			response.Fail(c, response.CodeTooManyReqs, "too many requests, please slow down")
			c.Abort()
			return
		}
		c.Next()
	}
}

// KeyByIP buckets by client IP — used for pre-auth endpoints like login.
func KeyByIP(c *gin.Context) string {
	return c.ClientIP()
}

// KeyByUser buckets by authenticated user id, falling back to IP if somehow
// anonymous — used for authoring endpoints behind Auth.
func KeyByUser(c *gin.Context) string {
	if uid := CurrentUserID(c); uid != 0 {
		return "u:" + uintToStr(uid)
	}
	return "ip:" + c.ClientIP()
}

func uintToStr(u uint) string {
	if u == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for u > 0 {
		i--
		buf[i] = byte('0' + u%10)
		u /= 10
	}
	return string(buf[i:])
}
