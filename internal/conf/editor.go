package conf

import (
	"arupa/internal/errs"
)

// configEditor applies operations to a copy-on-write candidate of the
// configuration. The *Owned flags record which maps were already cloned in
// this transaction, so shared state from the previous configuration is never
// mutated.
type configEditor struct {
	next Config

	usersOwned      bool
	groupsOwned     bool
	routeAllowOwned bool
	servicesOwned   bool
	pagesOwned      bool
	paramsOwned     map[string]bool
}

func newEditor(current Config) *configEditor {
	return &configEditor{
		next:        current,
		paramsOwned: make(map[string]bool),
	}
}

func pathError(format string, args ...any) *errs.Error {
	return errs.Newf(errs.KindInvalid, CodeInvalidPath, format, args...)
}

// apply dispatches one operation on the already parsed path segments.
func (e *configEditor) apply(operation Operation, segments []string) error {
	if operation.Type != OperationSet && operation.Type != OperationRemove {
		return errs.Newf(errs.KindInvalid, CodeInvalidValue, "unknown operation type %d", operation.Type)
	}
	if len(segments) == 0 || segments[0] == "" {
		return pathError("config root cannot be updated")
	}
	rest := segments[1:]
	switch ConfigField(segments[0]) {
	case ConfigFieldListen:
		return applyScalar(&e.next.Listen, operation, rest, segments[0])
	case ConfigFieldSessionTTL:
		return applyScalar(&e.next.SessionTTL, operation, rest, segments[0])
	case ConfigFieldTLS:
		return applyScalar(&e.next.TLS, operation, rest, segments[0])
	case ConfigFieldServiceDir:
		return applyScalar(&e.next.ServiceSystem.ServiceDir, operation, rest, segments[0])
	case ConfigFieldServiceTempDir:
		return applyScalar(&e.next.ServiceSystem.ServiceTempDir, operation, rest, segments[0])
	case ConfigFieldAllowUnpacked:
		return applyScalar(&e.next.ServiceSystem.AllowUnpacked, operation, rest, segments[0])
	case ConfigFieldLog:
		return e.applyLog(operation, rest)
	case ConfigFieldAPI:
		return e.applyAPI(operation, rest)
	case ConfigFieldUsers:
		return e.applyUsers(operation, rest)
	case ConfigFieldGroups:
		return e.applyGroups(operation, rest)
	case ConfigFieldRoute:
		return e.applyRoute(operation, rest)
	case ConfigFieldServices:
		return e.applyServices(operation, rest)
	case ConfigFieldVolumes:
		return e.applyVolumes(operation, rest)
	case ConfigFieldPages:
		return e.applyPages(operation, rest)
	default:
		return pathError("unknown or incorrectly cased field %q", segments[0])
	}
}

// applyScalar sets target to the operation value, or to its zero value on
// Remove. rest must be empty because a scalar has no children.
func applyScalar[T string | bool](target *T, operation Operation, rest []string, name string) error {
	if len(rest) != 0 {
		return pathError("%q is a scalar field", name)
	}
	return applyWhole(operation, func(value T) { *target = value }, func() {
		var zero T
		*target = zero
	})
}

// applyWhole replaces (Set) or clears (Remove) a complete value of type T.
func applyWhole[T any](operation Operation, set func(T), clear func()) error {
	if operation.Type == OperationRemove {
		clear()
		return nil
	}
	value, ok := operation.Value.(T)
	if !ok {
		return expectedType[T](operation.Value)
	}
	set(value)
	return nil
}

// applyEntry replaces or deletes one map entry. Removing a missing entry is a
// no-op. ensure makes the map safe to mutate and runs only when needed.
func applyEntry[T any](operation Operation, exists bool, ensure func(), set func(T), del func()) error {
	if operation.Type == OperationRemove {
		if exists {
			ensure()
			del()
		}
		return nil
	}
	value, ok := operation.Value.(T)
	if !ok {
		return expectedType[T](operation.Value)
	}
	ensure()
	set(value)
	return nil
}
