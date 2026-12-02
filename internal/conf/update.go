package conf

import (
	"bytes"
	"fmt"
	"reflect"

	"arupa/internal/errs"
)

// Update applies operations to the latest persistent document in order as one
// serialized transaction. It holds the cross-process lock for the whole
// read, edit and write. The persistent file is replaced before the edited
// configuration is published in memory.
func Update(operations ...Operation) error {
	release, err := lockForUpdate()
	if err != nil {
		return err
	}
	defer release()
	return updateLocked(operations)
}

// lockForUpdate takes the cross-process file lock and then the in-process
// mutex. The file lock is polled without holding the mutex so a busy lock does
// not block configuration readers.
func lockForUpdate() (release func(), err error) {
	for {
		configState.mu.RLock()
		path := configState.path
		configState.mu.RUnlock()

		unlockFile := func() {}
		if path != "" {
			if unlockFile, err = lockConfigFile(path); err != nil {
				return nil, err
			}
		}
		configState.mu.Lock()
		if configState.path == path {
			return func() {
				configState.mu.Unlock()
				unlockFile()
			}, nil
		}
		// The selected file changed while waiting for its lock; start over.
		configState.mu.Unlock()
		unlockFile()
	}
}

func updateLocked(operations []Operation) error {
	source, err := readConfigLocked()
	if err != nil {
		return err
	}
	diskConfig, err := decodeConfig(configState.path, source)
	if err != nil {
		return fileInvalid(err)
	}
	document, err := parseTOMLDocument(source)
	if err != nil {
		return errs.Wrap(errs.KindInternal, CodeIO, err, "failed to parse configuration document")
	}

	base := diskConfig
	if reflect.DeepEqual(configState.current, diskConfig) {
		// Preserve copy-on-write sharing in the normal case where the file has
		// not been edited externally since the last successful transaction.
		base = configState.current
	}
	editor := newEditor(base)
	for index, operation := range operations {
		if operation.Type == OperationSet && isNil(operation.Value) {
			return errs.Newf(errs.KindInvalid, CodeInvalidValue,
				"operation %d: set %s: nil value is not allowed", index, operation.Path)
		}
		segments, perr := parsePointer(operation.Path)
		if perr != nil {
			perr.Message = fmt.Sprintf("operation %d: %s", index, perr.Message)
			return perr
		}
		if err := editor.apply(operation, segments); err != nil {
			return operationError(index, operation, segments, err)
		}
		if err := document.apply(operation, segments); err != nil {
			return errs.Wrap(errs.KindInternal, CodeIO, err, "failed to edit configuration document")
		}
	}

	if err := invalidConfig(validateConfig(editor.next)); err != nil {
		return err
	}
	persisted := document.bytes()
	decoded, err := decodeConfig(configState.path, persisted)
	if err != nil {
		return errs.Wrap(errs.KindInternal, CodeIO, err, "edited configuration document is invalid")
	}
	if !reflect.DeepEqual(editor.next, decoded) {
		return errs.New(errs.KindInternal, CodeIO, "edited configuration document does not match requested update")
	}

	if !bytes.Equal(source, persisted) {
		if err := persistLocked(persisted); err != nil {
			return err
		}
	}
	if reflect.DeepEqual(configState.current, editor.next) {
		return nil
	}
	publishLocked(editor.next)
	return nil
}

// fileInvalid reports that the file on disk (edited externally) failed
// validation, keeping the individual problems as details.
func fileInvalid(err error) error {
	e, ok := errs.As(err)
	if !ok {
		return err
	}
	details := e.Details
	if len(details) == 0 {
		details = []*errs.Error{e}
	}
	return errs.Aggregate(errs.KindConflict, CodeFileInvalid, "configuration file on disk is invalid", details)
}

// operationError adds the operation index and path to an editor error.
func operationError(index int, operation Operation, segments []string, err error) error {
	e, ok := errs.As(err)
	if !ok {
		return err
	}
	e.Message = fmt.Sprintf("operation %d: %s %s: %s", index, operationName(operation.Type), operation.Path, e.Message)
	if e.Field == "" {
		e.Field = fieldPath(segments...)
	}
	return e
}

func isNil(value any) bool {
	if value == nil {
		return true
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflect.ValueOf(value).IsNil()
	default:
		return false
	}
}
