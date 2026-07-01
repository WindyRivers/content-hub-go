package middleware

import (
	"time"

	"github.com/WindyRivers/content-hub-go/pkg/logger"
	"github.com/WindyRivers/content-hub-go/pkg/response"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

const headerRequestID = "X-Request-ID"

// RequestID assigns each request a correlation id (honouring an inbound one if
// present) so logs across layers can be tied together — the first building block
// of the observability story Project 4 expands on.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		rid := c.GetHeader(headerRequestID)
		if rid == "" {
			rid = uuid.NewString()
		}
		c.Set("requestID", rid)
		c.Header(headerRequestID, rid)
		c.Next()
	}
}

// Logger emits one structured access-log line per request with method, path,
// status, latency and request id.
func Logger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		logger.L().Info("http_request",
			zap.String("method", c.Request.Method),
			zap.String("path", c.Request.URL.Path),
			zap.Int("status", c.Writer.Status()),
			zap.Duration("latency", time.Since(start)),
			zap.String("client_ip", c.ClientIP()),
			zap.Any("request_id", c.MustGet("requestID")),
		)
	}
}

// Recovery converts a panic into a clean 500 envelope and logs the stack, so a
// single bad request never takes down the process.
func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				logger.L().Error("panic recovered",
					zap.Any("error", r),
					zap.String("path", c.Request.URL.Path),
				)
				response.Fail(c, response.CodeInternal, "internal server error")
				c.Abort()
			}
		}()
		c.Next()
	}
}
