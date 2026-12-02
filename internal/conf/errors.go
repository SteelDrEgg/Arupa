package conf

import (
	"fmt"

	"arupa/internal/errs"

	"github.com/BurntSushi/toml"
)

// Stable error codes reported by this package.
const (
	CodeSyntax       = "config.syntax"
	CodeInvalid      = "config.invalid"
	CodeUnknownField = "config.unknown_field"
	CodeInvalidValue = "config.invalid_value"
	CodeInvalidPath  = "config.invalid_path"
	CodeFileInvalid  = "config.file_invalid"
	CodeIO           = "config.io"
	CodeLocked       = "config.locked"
)

// ioError reports a failed file operation. The message is path-free because it
// can reach an HTTP client; the OS error (with the path) is kept as the cause.
func ioError(message string, cause error) *errs.Error {
	return errs.Wrap(errs.KindInternal, CodeIO, cause, message)
}

// valueError describes one invalid configuration value at field.
func valueError(field, format string, args ...any) *errs.Error {
	return errs.Newf(errs.KindInvalid, CodeInvalidValue, format, args...).WithField(field)
}

// fieldPath renders TOML key parts as a dotted path, quoting parts that are
// not valid bare keys.
func fieldPath(parts ...string) string {
	return toml.Key(parts).String()
}

// invalidConfig aggregates validation problems; it is nil when there are none.
// The result is typed error so callers can return it directly.
func invalidConfig(details []*errs.Error) error {
	if e := errs.Aggregate(errs.KindInvalid, CodeInvalid, "invalid configuration", details); e != nil {
		return e
	}
	return nil
}

func expectedType[T any](got any) *errs.Error {
	var want T
	return errs.New(errs.KindInvalid, CodeInvalidValue, fmt.Sprintf("expected %T, got %T", want, got))
}
