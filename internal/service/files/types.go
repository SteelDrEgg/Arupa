// Package files implements session-scoped, volume-confined binary file access.
package files

import (
	"errors"
	"io/fs"
	"os"
)

const (
	MaxChunk      = 1 << 20
	MaxHandles    = 128
	MaxDirEntries = 1024
)

// These values are shared with FileErrorCode in the wire protocol.
const (
	NotFound = 1 + iota
	PermissionDenied
	AlreadyExists
	InvalidArgument
	TooLarge
	IOError
	Closed
	Unsupported
	ResourceExhausted
)

type Error struct {
	Code    int
	Message string
}

func (e *Error) Error() string                { return e.Message }
func failure(code int, message string) *Error { return &Error{code, message} }
func fileError(err error) *Error {
	if err == nil {
		return nil
	}
	var typed *Error
	if errors.As(err, &typed) {
		return typed
	}
	code := IOError
	switch {
	case errors.Is(err, fs.ErrNotExist):
		code = NotFound
	case errors.Is(err, fs.ErrPermission):
		code = PermissionDenied
	case errors.Is(err, fs.ErrExist):
		code = AlreadyExists
	case errors.Is(err, fs.ErrInvalid):
		code = InvalidArgument
	case errors.Is(err, os.ErrClosed):
		code = Closed
	}
	// Strip paths from host errors; services only need the operation and reason.
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		err = linkErr.Err
	}
	return failure(code, err.Error())
}

type Position struct {
	Base   int
	Offset int64
}
type Info struct {
	Name             string
	Size             int64
	IsDir            bool
	ModifiedUnixNano int64
}

func infoOf(info fs.FileInfo) *Info {
	return &Info{info.Name(), info.Size(), info.IsDir(), info.ModTime().UnixNano()}
}

// Request/Reply are also the private helper protocol. Root and ID are assigned
// by the kernel; services can only supply a volume alias and an opaque handle.
type Request struct {
	Op, Volume, Path, NewPath, Handle, Root, After string
	ID                                             uint64
	Mode                                           int
	Position                                       *Position
	Length                                         uint32
	Size                                           int64
	Data                                           []byte
	Parents, Content                               bool
}
type Reply struct {
	Handle    string
	ID        uint64
	Names     []string
	Data      []byte
	Written   uint32
	EOF       bool
	Info      *Info
	Entries   []Info
	NextAfter string
	Error     *Error
}
