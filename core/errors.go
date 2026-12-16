// Package core contains platform-neutral runtime primitives shared by IM and RTC.
package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrorKind classifies errors without changing legacy numeric server error codes.
type ErrorKind string

const (
	KindInvalidArgument ErrorKind = "invalid_argument"
	KindInvalidState    ErrorKind = "invalid_state"
	KindNotInitialized  ErrorKind = "not_initialized"
	KindNotLoggedIn     ErrorKind = "not_logged_in"
	KindAlreadyLoggedIn ErrorKind = "already_logged_in"
	KindClosed          ErrorKind = "closed"
	KindCanceled        ErrorKind = "canceled"
	KindTimeout         ErrorKind = "timeout"
	KindTokenInvalid    ErrorKind = "token_invalid"
	KindTokenRefresh    ErrorKind = "token_refresh_failed"
	KindDeviceStore     ErrorKind = "device_store"
	KindStorage         ErrorKind = "storage"
	KindTransport       ErrorKind = "transport"
	KindInternal        ErrorKind = "internal"
)

// Error is the unified error type. Code keeps the existing server/business code
// semantics (0 means not assigned by a server protocol).
type Error struct {
	Code        int32
	Kind        ErrorKind
	OperationID string
	Message     string
	Cause       error
	Retryable   bool
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("aim: ")
	if e.Kind != "" {
		b.WriteString(string(e.Kind))
	}
	if e.Code != 0 {
		fmt.Fprintf(&b, " code=%d", e.Code)
	}
	if e.OperationID != "" {
		fmt.Fprintf(&b, " op=%s", e.OperationID)
	}
	if e.Message != "" {
		b.WriteString(": ")
		b.WriteString(e.Message)
	}
	if e.Cause != nil {
		b.WriteString(": ")
		b.WriteString(e.Cause.Error())
	}
	return b.String()
}

func (e *Error) Unwrap() error { return e.Cause }

// NewError creates a unified error with optional cause.
func NewError(kind ErrorKind, code int32, operationID, message string, cause error) *Error {
	return &Error{Code: code, Kind: kind, OperationID: operationID, Message: message, Cause: cause}
}

// WrapError adds context while preserving an existing unified error.
func WrapError(err error, kind ErrorKind, operationID, message string) error {
	if err == nil {
		return nil
	}
	var existing *Error
	if errors.As(err, &existing) {
		cp := *existing
		if cp.Message == "" {
			cp.Message = message
		} else if message != "" && cp.Message != message {
			cp.Message = message + ": " + cp.Message
		}
		if cp.OperationID == "" {
			cp.OperationID = operationID
		}
		if cp.Kind == "" {
			cp.Kind = kind
		}
		return &cp
	}
	return NewError(kind, 0, operationID, message, err)
}

// AsError extracts a unified error if present.
func AsError(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// Code returns the business/server code carried by err, or 0.
func Code(err error) int32 {
	if e, ok := AsError(err); ok {
		return e.Code
	}
	type coder interface{ Code() int32 }
	var c coder
	if errors.As(err, &c) {
		return c.Code()
	}
	return 0
}

// IsContextError maps context cancellation/deadline to unified kinds.
func IsContextError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) {
		return NewError(KindCanceled, 0, "", "context canceled", context.Canceled)
	}
	if errors.Is(err, context.DeadlineExceeded) || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return NewError(KindTimeout, 0, "", "context deadline exceeded", context.DeadlineExceeded)
	}
	return err
}
