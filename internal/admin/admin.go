// Package admin is the application service layer of the management API. It
// owns every operation behind the HTTP handlers that is not HTTP decoding or
// encoding: building configuration operations, creating directories,
// rescanning services and computing requires_restart.
package admin

import (
	"arupa/internal/conf"
	"arupa/internal/errs"
	"arupa/internal/service"
	"arupa/internal/service/spec"
)

// Error codes emitted by this package, in addition to the config, auth and
// service codes passed through from the packages it calls.
const (
	CodeMissingField   = "request.missing_field"
	CodeEmptyPatch     = "request.empty_patch"
	CodeUserNotFound   = "user.not_found"
	CodeGroupNotFound  = "group.not_found"
	CodeInvalidPattern = "access.invalid_pattern"
	CodeDirInvalid     = "service.dir_invalid"
)

// Services is the part of the service manager that admin uses.
type Services interface {
	Scan() error
	Entries() []service.ServiceEntry
	Running() []*spec.ServiceRecord
	Start(name string) error
	Stop(name string) error
	Restart(name string) error
	TempDirRequiresRestart() bool
}

// Applied records the immutable configuration values used to construct the
// running kernel process. They are runtime facts used only to derive
// requires_restart.
type Applied struct {
	Listen string
	TLS    bool
	Log    conf.LogConfig
}

// Setting is a configuration value together with whether the running process
// still uses a different one.
type Setting[T any] struct {
	Value           T
	RequiresRestart bool
}

// Admin implements the management operations. All methods return *errs.Error
// values (as error) on failure.
type Admin struct {
	services Services
	applied  Applied
}

// New returns an Admin for the given service manager and applied
// configuration.
func New(services Services, applied Applied) *Admin {
	return &Admin{services: services, applied: applied}
}

func missing(field string) error {
	return errs.Newf(errs.KindInvalid, CodeMissingField, "%s is required", field).WithField(field)
}

// fromConf passes an error from conf or auth through, wrapping anything that
// is not already an *errs.Error as an internal error.
func fromConf(err error) error {
	return errs.From(err, errs.KindInternal, conf.CodeIO)
}

func cloneStrings(values []string) []string {
	return append([]string{}, values...)
}
