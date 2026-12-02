// Package errs is the kernel's unified error model.
//
// An *Error carries a Kind (which selects the HTTP status and CLI exit code),
// a stable dotted Code, a human-readable Message that is safe to show to an
// authenticated administrator, and optional Field, Pos, Details and Cause.
// Cause is for logs and the local CLI only and is never sent over HTTP.
package errs

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Kind classifies an error independently of its transport.
type Kind uint8

const (
	KindInternal         Kind = iota // HTTP 500, generic code "internal"
	KindInvalid                      // 400 "invalid"
	KindUnauthenticated              // 401 "unauthenticated"
	KindForbidden                    // 403 "forbidden"
	KindNotFound                     // 404 "not_found"
	KindMethodNotAllowed             // 405 "method_not_allowed"
	KindConflict                     // 409 "conflict"
	KindTooLarge                     // 413 "too_large"
	KindFailed                       // 502 "failed" (a service runtime/package failed)
	KindUnavailable                  // 503 "unavailable"
)

// HTTPStatus returns the HTTP status code for k.
func (k Kind) HTTPStatus() int {
	switch k {
	case KindInvalid:
		return http.StatusBadRequest
	case KindUnauthenticated:
		return http.StatusUnauthorized
	case KindForbidden:
		return http.StatusForbidden
	case KindNotFound:
		return http.StatusNotFound
	case KindMethodNotAllowed:
		return http.StatusMethodNotAllowed
	case KindConflict:
		return http.StatusConflict
	case KindTooLarge:
		return http.StatusRequestEntityTooLarge
	case KindFailed:
		return http.StatusBadGateway
	case KindUnavailable:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

// Code returns the generic code for k, used when an Error has no Code.
func (k Kind) Code() string {
	switch k {
	case KindInvalid:
		return "invalid"
	case KindUnauthenticated:
		return "unauthenticated"
	case KindForbidden:
		return "forbidden"
	case KindNotFound:
		return "not_found"
	case KindMethodNotAllowed:
		return "method_not_allowed"
	case KindConflict:
		return "conflict"
	case KindTooLarge:
		return "too_large"
	case KindFailed:
		return "failed"
	case KindUnavailable:
		return "unavailable"
	default:
		return "internal"
	}
}

// ExitCode returns the process exit code for a fatal error of kind k.
func (k Kind) ExitCode() int {
	if k == KindInvalid {
		return 2
	}
	return 1
}

// KindForStatus maps an HTTP status code to the closest Kind.
func KindForStatus(status int) Kind {
	switch status {
	case http.StatusBadRequest:
		return KindInvalid
	case http.StatusUnauthorized:
		return KindUnauthenticated
	case http.StatusForbidden:
		return KindForbidden
	case http.StatusNotFound:
		return KindNotFound
	case http.StatusMethodNotAllowed:
		return KindMethodNotAllowed
	case http.StatusConflict:
		return KindConflict
	case http.StatusRequestEntityTooLarge:
		return KindTooLarge
	case http.StatusBadGateway:
		return KindFailed
	case http.StatusServiceUnavailable:
		return KindUnavailable
	default:
		if status >= 400 && status < 500 {
			return KindInvalid
		}
		return KindInternal
	}
}

// Pos is a position in a file. Line and Column are 1-based; zero means unknown.
type Pos struct {
	File         string
	Line, Column int
}

// Error is the kernel's structured error.
type Error struct {
	Kind    Kind
	Code    string   // stable dotted code, e.g. "config.invalid_value"; empty means Kind.Code()
	Message string   // human readable, English, safe to show to an authenticated admin
	Field   string   // optional, e.g. TOML dotted path "Services.web.Restart"
	Pos     *Pos     // optional position in a file
	Details []*Error // optional individual problems
	Cause   error    // underlying error; logged / shown on the CLI, never sent over HTTP
}

// New returns an Error without a cause.
func New(kind Kind, code, message string) *Error {
	return &Error{Kind: kind, Code: code, Message: message}
}

// Newf is New with a formatted message.
func Newf(kind Kind, code, format string, args ...any) *Error {
	return New(kind, code, fmt.Sprintf(format, args...))
}

// Wrap returns an Error whose Cause is cause.
func Wrap(kind Kind, code string, cause error, message string) *Error {
	return &Error{Kind: kind, Code: code, Message: message, Cause: cause}
}

// WithField sets Field and returns e.
func (e *Error) WithField(field string) *Error {
	e.Field = field
	return e
}

// WithPos sets Pos and returns e.
func (e *Error) WithPos(p Pos) *Error {
	e.Pos = &p
	return e
}

// Aggregate groups details into one error. It returns nil when details is empty.
func Aggregate(kind Kind, code, message string, details []*Error) *Error {
	if len(details) == 0 {
		return nil
	}
	return &Error{Kind: kind, Code: code, Message: message, Details: details}
}

// EffectiveCode returns Code, or the generic code of Kind when Code is empty.
func (e *Error) EffectiveCode() string {
	if e.Code != "" {
		return e.Code
	}
	return e.Kind.Code()
}

// Error renders the error for logs: position and field prefix, message, cause.
func (e *Error) Error() string {
	var b strings.Builder
	e.writeLine(&b, true)
	for i, d := range e.Details {
		if i == 0 {
			b.WriteString(" (")
		} else {
			b.WriteString("; ")
		}
		d.writeLine(&b, true)
		if i == len(e.Details)-1 {
			b.WriteByte(')')
		}
	}
	return b.String()
}

func (e *Error) writeLine(b *strings.Builder, withCause bool) {
	if e.Pos != nil {
		b.WriteString(e.Pos.String())
		b.WriteString(": ")
	}
	if e.Field != "" {
		b.WriteString(e.Field)
		b.WriteString(": ")
	}
	b.WriteString(e.Message)
	if withCause && e.Cause != nil {
		b.WriteString(": ")
		b.WriteString(e.Cause.Error())
	}
}

// location renders Pos and Field, or "" when neither is set.
func (e *Error) location() string {
	switch {
	case e.Pos != nil && e.Field != "":
		return e.Pos.String() + ": " + e.Field
	case e.Pos != nil:
		return e.Pos.String()
	default:
		return e.Field
	}
}

// Unwrap returns the underlying cause.
func (e *Error) Unwrap() error { return e.Cause }

// String renders p as file:line:col, omitting unknown parts.
func (p Pos) String() string {
	var b strings.Builder
	b.WriteString(p.File)
	if p.Line > 0 {
		if b.Len() > 0 {
			b.WriteByte(':')
		}
		fmt.Fprintf(&b, "%d", p.Line)
		if p.Column > 0 {
			fmt.Fprintf(&b, ":%d", p.Column)
		}
	}
	return b.String()
}

// As reports whether err contains an *Error and returns it.
func As(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// From returns err as an *Error. An existing *Error is returned as is;
// otherwise err is wrapped with the fallback kind and code.
func From(err error, fallback Kind, code string) *Error {
	if err == nil {
		return nil
	}
	if e, ok := As(err); ok {
		return e
	}
	message := err.Error()
	if fallback == KindInternal {
		message = "internal error"
	}
	return Wrap(fallback, code, err, message)
}

// Fprint renders err for a command-line operator. Causes are included because
// the reader is the local operator.
func Fprint(w io.Writer, err error) {
	if err == nil {
		return
	}
	e, ok := As(err)
	if !ok {
		fmt.Fprintf(w, "error: %v\n", err)
		return
	}
	var b strings.Builder
	b.WriteString("error: ")
	b.WriteString(e.Message)
	if e.Cause != nil {
		b.WriteString(": ")
		b.WriteString(e.Cause.Error())
	}
	b.WriteByte('\n')
	if loc := e.location(); loc != "" {
		b.WriteString("  " + loc + "\n")
	}
	for _, d := range e.Details {
		b.WriteString("  ")
		d.writeLine(&b, true)
		b.WriteByte('\n')
	}
	io.WriteString(w, b.String())
}

// ExitCode returns the process exit code for err.
func ExitCode(err error) int {
	if e, ok := As(err); ok {
		return e.Kind.ExitCode()
	}
	return 1
}
