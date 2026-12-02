package runner

import (
	"fmt"

	"arupa/internal/errs"
	"arupa/internal/service/spec"
)

// startFailed reports a load failure. The message must not contain host paths;
// OS and backend errors, which do, belong in cause.
func startFailed(cause error, message string) *errs.Error {
	return errs.Wrap(errs.KindFailed, spec.CodeStartFailed, cause, message)
}

func startFailedf(cause error, format string, args ...any) *errs.Error {
	return startFailed(cause, fmt.Sprintf(format, args...))
}
