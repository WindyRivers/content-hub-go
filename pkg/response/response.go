// Package response defines the unified JSON envelope and helpers used by every
// HTTP handler. A single, consistent shape ({code, message, data}) keeps the
// API predictable for clients and centralises error translation.
package response

import (
	"github.com/gin-gonic/gin"
)

// Envelope is the response body returned by every endpoint.
type Envelope struct {
	Code    Code        `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

// OK writes a 200 success envelope.
func OK(c *gin.Context, data interface{}) {
	c.JSON(200, Envelope{Code: CodeOK, Message: "ok", Data: data})
}

// Created writes a 201 success envelope.
func Created(c *gin.Context, data interface{}) {
	c.JSON(201, Envelope{Code: CodeOK, Message: "created", Data: data})
}

// Error writes the appropriate status and envelope for err. Any error type is
// accepted; non-AppErrors become a generic 500 so internal details never leak.
func Error(c *gin.Context, err error) {
	ae := AsAppError(err)
	c.JSON(ae.HTTPStatus(), Envelope{Code: ae.Code, Message: ae.Message})
}

// Fail is a convenience for writing an explicit code + message.
func Fail(c *gin.Context, code Code, message string) {
	c.JSON(code.httpStatus(), Envelope{Code: code, Message: message})
}
