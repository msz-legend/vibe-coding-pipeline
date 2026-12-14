package domain

import "errors"

var (
	ErrValidation = errors.New("validation error")
	ErrForbidden  = errors.New("forbidden")
	ErrNotFound   = errors.New("not found")
	ErrConflict   = errors.New("conflict")
)

// AppError carries a sentinel and a human-readable message.
type AppError struct {
	Kind    error
	Message string
}

func (e *AppError) Error() string { return e.Message }
func (e *AppError) Unwrap() error { return e.Kind }

func Validation(msg string) error { return &AppError{Kind: ErrValidation, Message: msg} }
func Forbidden(msg string) error  { return &AppError{Kind: ErrForbidden, Message: msg} }
func NotFound(msg string) error   { return &AppError{Kind: ErrNotFound, Message: msg} }
func Conflict(msg string) error   { return &AppError{Kind: ErrConflict, Message: msg} }
