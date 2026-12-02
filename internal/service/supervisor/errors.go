package supervisor

import (
	"context"
	"errors"
	"fmt"

	"arupa/internal/errs"
	"arupa/internal/service/spec"
)

func errNameRequired() *errs.Error {
	return errs.New(errs.KindInvalid, spec.CodeNameRequired, "service name is required")
}

func errNotFound(name string) *errs.Error {
	return errs.Newf(errs.KindNotFound, spec.CodeNotFound, "service %q was not found in scan results", name)
}

func errBusy(name string, status ServiceStatus) *errs.Error {
	return errs.Newf(errs.KindConflict, spec.CodeBusy,
		"service %q is %s (finish stopping retained resources before starting)", name, status)
}

func errClosed() *errs.Error {
	return errs.New(errs.KindUnavailable, spec.CodeClosed, "service manager is closed")
}

func errCanceled(name string) *errs.Error {
	return errs.Newf(errs.KindConflict, spec.CodeCanceled, "operation on service %q was canceled by a stop request", name)
}

func errStopFailed(name string, cause error) *errs.Error {
	return errs.Wrap(errs.KindFailed, spec.CodeStopFailed, cause, fmt.Sprintf("failed to unload service %q", name))
}

// classifyStart turns any load failure into a classified error. Errors that
// already carry a classification keep it; a canceled load means a manual stop
// won over this operation.
func classifyStart(name string, err error) error {
	if e, ok := errs.As(err); ok && e.Code == spec.CodeStopFailed {
		return err
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return errCanceled(name)
	case errors.Is(err, context.DeadlineExceeded):
		return errs.Wrap(errs.KindFailed, spec.CodeStartFailed, err, fmt.Sprintf("service %q start timed out", name))
	}
	if _, ok := errs.As(err); ok {
		return err
	}
	return errs.Wrap(errs.KindFailed, spec.CodeStartFailed, err, fmt.Sprintf("failed to start service %q", name))
}

// publicMessage returns err's client-safe text, without causes that may carry
// host paths.
func publicMessage(err error) string {
	if e, ok := errs.As(err); ok {
		return e.Message
	}
	return "operation failed"
}
