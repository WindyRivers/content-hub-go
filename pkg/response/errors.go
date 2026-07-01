package response

import (
	"errors"
	"fmt"
	"net/http"
)

// Code is a stable, machine-readable business error code returned to clients in
// the JSON envelope. HTTP status codes describe transport-level outcomes; these
// codes let clients branch on specific business conditions.
type Code int

const (
	CodeOK Code = 0

	// Generic buckets.
	CodeBadRequest   Code = 40000
	CodeUnauthorized Code = 40100
	CodeForbidden    Code = 40300
	CodeNotFound     Code = 40400
	CodeConflict     Code = 40900
	CodeTooManyReqs  Code = 42900
	CodeInternal     Code = 50000

	// Specific business conditions worth distinguishing on the client.
	CodeValidation      Code = 40001
	CodeUserExists      Code = 40901
	CodeInvalidCred     Code = 40101
	CodeTokenInvalid    Code = 40102
	CodePostNotFound    Code = 40401
	CodeCommentNotFound Code = 40402
	CodeSelfFollow      Code = 40002
)

// httpStatus maps a business Code onto the HTTP status it should ride on.
func (c Code) httpStatus() int {
	switch {
	case c == CodeOK:
		return http.StatusOK
	case c >= 40000 && c < 40100:
		return http.StatusBadRequest
	case c >= 40100 && c < 40200:
		return http.StatusUnauthorized
	case c >= 40300 && c < 40400:
		return http.StatusForbidden
	case c >= 40400 && c < 40500:
		return http.StatusNotFound
	case c >= 40900 && c < 41000:
		return http.StatusConflict
	case c >= 42900 && c < 43000:
		return http.StatusTooManyRequests
	default:
		return http.StatusInternalServerError
	}
}

// AppError is the single error type flowing through the service and repository
// layers. Handlers (or the recovery/error middleware) translate it into an HTTP
// response. Wrapping is supported via Unwrap so errors.Is/As keep working.
type AppError struct {
	Code    Code
	Message string
	err     error // wrapped low-level cause, never leaked to clients
}

func (e *AppError) Error() string {
	if e.err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.err)
	}
	return e.Message
}

func (e *AppError) Unwrap() error { return e.err }

// HTTPStatus exposes the transport status for the error.
func (e *AppError) HTTPStatus() int { return e.Code.httpStatus() }

// New creates an AppError with a client-facing message.
func New(code Code, message string) *AppError {
	return &AppError{Code: code, Message: message}
}

// Wrap attaches a low-level cause to a client-facing AppError. The cause is
// logged but never serialized to the client.
func Wrap(code Code, message string, err error) *AppError {
	return &AppError{Code: code, Message: message, err: err}
}

// AsAppError extracts an *AppError from err, or synthesises a generic internal
// error if err is not already one. This lets middleware handle any error
// uniformly.
func AsAppError(err error) *AppError {
	var ae *AppError
	if errors.As(err, &ae) {
		return ae
	}
	return Wrap(CodeInternal, "internal server error", err)
}
