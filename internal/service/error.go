// Package service holds the business rules. Every client (HTTP, MCP, CLI and
// scripts) goes through it.
package service

// Code is a stable, machine-readable error classification.
type Code string

const (
	CodeInternal         Code = "internal"
	CodeNotFound         Code = "not_found"
	CodeConflict         Code = "conflict"
	CodeBadRequest       Code = "bad_request"
	CodeValidationFailed Code = "validation_failed"
)

// FieldError names an input field at fault.
type FieldError struct {
	Field   string
	Message string
}

// Error is a typed service error. Message is shown to the caller, except for
// CodeInternal; Err is the cause, for logs only.
type Error struct {
	Code    Code
	Message string
	Fields  []FieldError
	Err     error
}

func (e *Error) Error() string {
	s := string(e.Code)
	if e.Message != "" {
		s += ": " + e.Message
	}
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

// Unwrap exposes the cause for errors.Is and errors.As.
func (e *Error) Unwrap() error { return e.Err }

// NewError builds a typed service error.
func NewError(code Code, message string, err error) *Error {
	return &Error{Code: code, Message: message, Err: err}
}

// NewValidationError reports invalid input. The first field's message is also
// the error's message.
func NewValidationError(first FieldError, rest ...FieldError) *Error {
	return &Error{
		Code:    CodeValidationFailed,
		Message: first.Message,
		Fields:  append([]FieldError{first}, rest...),
	}
}
