package handler

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

// validationMessage turns validator errors into a single human-readable string
// so clients get an actionable message instead of Go's raw error dump.
func validationMessage(err error) string {
	var verrs validator.ValidationErrors
	if errors.As(err, &verrs) && len(verrs) > 0 {
		e := verrs[0]
		switch e.Tag() {
		case "required":
			return fmt.Sprintf("field '%s' is required", e.Field())
		case "email":
			return fmt.Sprintf("field '%s' must be a valid email", e.Field())
		case "min":
			return fmt.Sprintf("field '%s' must be at least %s characters", e.Field(), e.Param())
		case "max":
			return fmt.Sprintf("field '%s' must be at most %s characters", e.Field(), e.Param())
		case "url":
			return fmt.Sprintf("field '%s' must be a valid URL", e.Field())
		case "alphanum":
			return fmt.Sprintf("field '%s' must be alphanumeric", e.Field())
		default:
			return fmt.Sprintf("field '%s' failed validation '%s'", e.Field(), e.Tag())
		}
	}
	return "invalid request payload"
}

// queryLimit parses an optional ?limit= query param, defaulting to 0 (the
// service then applies its own default/clamp).
func queryLimit(c *gin.Context) int {
	if v := c.Query("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return 0
}
