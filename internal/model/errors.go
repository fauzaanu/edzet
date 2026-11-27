package model

type ErrorCode string

const (
	ErrValidation   ErrorCode = "validation"
	ErrNotFound     ErrorCode = "not_found"
	ErrConflict     ErrorCode = "conflict"
	ErrUnauthorized ErrorCode = "unauthorized"
	ErrBusy         ErrorCode = "busy"
	ErrUnavailable  ErrorCode = "unavailable"
)

type Error struct {
	Code         ErrorCode `json:"code"`
	Message      string    `json:"message"`
	CommandIndex *int      `json:"commandIndex,omitempty"`
}

func (e *Error) Error() string { return e.Message }

func (e *Error) Is(target error) bool { return target == e.Code }

func (c ErrorCode) Error() string { return string(c) }
