package files

import (
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

type openFile struct {
	mu                             sync.Mutex
	file                           *os.File
	readable, writable, appendMode bool
}
type backend struct {
	mu      sync.Mutex
	files   map[uint64]*openFile
	next    uint64
	content *os.Root
}

func newBackend() *backend { return &backend{files: make(map[uint64]*openFile)} }
func (b *backend) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, entry := range b.files {
		entry.mu.Lock()
		entry.file.Close()
		entry.mu.Unlock()
		delete(b.files, id)
	}
	if b.content != nil {
		b.content.Close()
	}
}

func cleanPath(name string) (string, error) {
	if name == "" {
		return ".", nil
	}
	if strings.ContainsAny(name, "\\:\x00") || strings.HasPrefix(name, "/") {
		return "", failure(InvalidArgument, "path must be relative and use '/' separators")
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", failure(InvalidArgument, "parent path components are forbidden")
		}
	}
	return filepath.FromSlash(path.Clean(name)), nil
}

func flagsForMode(mode int) (flag int, read, write, appendMode bool, err error) {
	switch mode {
	case 1:
		return os.O_RDONLY, true, false, false, nil
	case 2:
		return os.O_RDWR, true, true, false, nil
	case 3:
		return os.O_WRONLY | os.O_CREATE | os.O_TRUNC, false, true, false, nil
	case 4:
		return os.O_RDWR | os.O_CREATE | os.O_TRUNC, true, true, false, nil
	case 5:
		return os.O_WRONLY | os.O_CREATE | os.O_APPEND, false, true, true, nil
	case 6:
		return os.O_RDWR | os.O_CREATE | os.O_APPEND, true, true, true, nil
	case 7:
		return os.O_WRONLY | os.O_CREATE | os.O_EXCL, false, true, false, nil
	case 8:
		return os.O_RDWR | os.O_CREATE | os.O_EXCL, true, true, false, nil
	default:
		return 0, false, false, false, failure(InvalidArgument, "invalid file mode")
	}
}

func offsetFor(f *os.File, p *Position) (int64, error) {
	if p == nil {
		return 0, failure(InvalidArgument, "position is required")
	}
	base := int64(0)
	switch p.Base {
	case 0:
	case 1:
		info, err := f.Stat()
		if err != nil {
			return 0, err
		}
		base = info.Size()
	default:
		return 0, failure(InvalidArgument, "invalid position base")
	}
	if p.Offset > 0 && base > math.MaxInt64-p.Offset || p.Offset < -base {
		return 0, failure(InvalidArgument, "position is outside the valid range")
	}
	return base + p.Offset, nil
}

func (b *backend) do(req Request) (reply Reply) {
	if req.Op == "OpenFile" || req.Op == "StatPath" || req.Op == "ReadDir" || req.Op == "Mkdir" || req.Op == "Remove" || req.Op == "Rename" {
		reply.Error = fileError(b.pathOperation(req, &reply))
		return
	}
	b.mu.Lock()
	entry := b.files[req.ID]
	if entry != nil {
		entry.mu.Lock()
	}
	if req.Op == "CloseFile" {
		delete(b.files, req.ID)
	}
	b.mu.Unlock()
	if entry == nil {
		reply.Error = failure(Closed, "file handle is closed or invalid")
		return
	}
	defer entry.mu.Unlock()
	var err error
	switch req.Op {
	case "CloseFile":
		err = entry.file.Close()
	case "ReadFile":
		if !entry.readable {
			err = failure(PermissionDenied, "handle is not readable")
			break
		}
		if req.Length > MaxChunk {
			err = failure(TooLarge, "read exceeds 1 MiB")
			break
		}
		var offset int64
		offset, err = offsetFor(entry.file, req.Position)
		if err != nil {
			break
		}
		if offset > math.MaxInt64-int64(req.Length) {
			err = failure(InvalidArgument, "read position overflows")
			break
		}
		reply.Data = make([]byte, int(req.Length))
		var n int
		n, err = entry.file.ReadAt(reply.Data, offset)
		reply.Data = reply.Data[:n]
		if err == io.EOF {
			reply.EOF = true
			err = nil
		}
	case "WriteFile":
		if !entry.writable {
			err = failure(PermissionDenied, "handle is not writable")
			break
		}
		if len(req.Data) > MaxChunk {
			err = failure(TooLarge, "write exceeds 1 MiB")
			break
		}
		var n int
		if entry.appendMode {
			if req.Position != nil {
				err = failure(InvalidArgument, "append writes must omit position")
				break
			}
			n, err = entry.file.Write(req.Data)
		} else {
			var offset int64
			offset, err = offsetFor(entry.file, req.Position)
			if err != nil {
				break
			}
			if offset > math.MaxInt64-int64(len(req.Data)) {
				err = failure(InvalidArgument, "write position overflows")
				break
			}
			n, err = entry.file.WriteAt(req.Data, offset)
		}
		reply.Written = uint32(n)
		if err == nil && n != len(req.Data) {
			err = io.ErrShortWrite
		}
	case "StatFile":
		var info fs.FileInfo
		info, err = entry.file.Stat()
		if err == nil {
			reply.Info = infoOf(info)
		}
	case "ResizeFile":
		if !entry.writable {
			err = failure(PermissionDenied, "handle is not writable")
		} else if req.Size < 0 {
			err = failure(InvalidArgument, "size cannot be negative")
		} else {
			err = entry.file.Truncate(req.Size)
		}
	case "SyncFile":
		err = entry.file.Sync()
	default:
		err = failure(InvalidArgument, "unknown file operation")
	}
	reply.Error = fileError(err)
	return
}

func (b *backend) pathOperation(req Request, reply *Reply) error {
	name, err := cleanPath(req.Path)
	if err != nil {
		return err
	}
	var root *os.Root
	directory := true
	if req.Content && b.content != nil {
		root = b.content
	} else {
		rootPath, err := filepath.Abs(req.Root)
		if err != nil {
			return err
		}
		info, statErr := os.Lstat(rootPath)
		if statErr != nil && !os.IsNotExist(statErr) {
			return statErr
		}
		if statErr == nil && info.Mode()&os.ModeSymlink != 0 {
			return failure(PermissionDenied, "volume root cannot be a symbolic link")
		}
		if statErr == nil && !info.IsDir() && !info.Mode().IsRegular() {
			return failure(InvalidArgument, "volume must be a regular file or directory")
		}
		directory = statErr == nil && info.IsDir()
		if !directory {
			if name != "." {
				return failure(InvalidArgument, "single-file volume requires an empty path")
			}
			name = filepath.Base(rootPath)
			rootPath = filepath.Dir(rootPath)
		}
		root, err = os.OpenRoot(rootPath)
		if err != nil {
			return err
		}
		defer root.Close()
		if directory {
			opened, err := root.Stat(".")
			if err != nil {
				return err
			}
			if !os.SameFile(info, opened) {
				return failure(PermissionDenied, "volume root changed while opening")
			}
		}
	}
	if req.Op == "OpenFile" {
		flags, read, write, appendMode, err := flagsForMode(req.Mode)
		if err != nil {
			return err
		}
		if info, err := root.Stat(name); err == nil && !info.Mode().IsRegular() {
			return failure(InvalidArgument, "only regular files can be opened")
		} else if err != nil && !os.IsNotExist(err) {
			return err
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		if len(b.files) >= MaxHandles {
			return failure(ResourceExhausted, "too many open files")
		}
		// Delay truncation until the opened object and single-file boundary are verified.
		f, err := root.OpenFile(name, (flags&^os.O_TRUNC)|nonblockFlag(), 0o666)
		if err != nil {
			return err
		}
		info, err := f.Stat()
		if err != nil {
			f.Close()
			return err
		}
		if !info.Mode().IsRegular() {
			f.Close()
			return failure(InvalidArgument, "only regular files can be opened")
		}

		if !directory {
			linkInfo, err := root.Lstat(name)
			if err != nil {
				f.Close()
				return err
			}
			if !linkInfo.Mode().IsRegular() || !os.SameFile(info, linkInfo) {
				f.Close()
				return failure(PermissionDenied, "single-file volume cannot follow a symbolic link")
			}
		}
		if flags&os.O_TRUNC != 0 {
			if err := f.Truncate(0); err != nil {
				f.Close()
				return err
			}
		}
		b.next++
		b.files[b.next] = &openFile{file: f, readable: read, writable: write, appendMode: appendMode}
		reply.ID = b.next
		return nil
	}
	switch req.Op {
	case "StatPath":
		var info fs.FileInfo
		if directory {
			info, err = root.Stat(name)
		} else {
			info, err = root.Lstat(name)
			if err == nil && !info.Mode().IsRegular() {
				return failure(PermissionDenied, "single-file volume cannot follow a symbolic link")
			}
		}
		if err != nil {
			return err
		}
		reply.Info = infoOf(info)
		return nil
	case "ReadDir":
		if !directory {
			return failure(InvalidArgument, "volume is a file")
		}
		limit := int(req.Length)
		if limit == 0 {
			limit = 256
		}
		if limit > MaxDirEntries {
			return failure(TooLarge, "directory page exceeds 1024 entries")
		}
		return readDirectory(root, name, req.After, limit, reply)
	case "Mkdir":
		if !directory || name == "." {
			return failure(InvalidArgument, "cannot create volume root")
		}
		if req.Parents {
			return root.MkdirAll(name, 0o777)
		}
		return root.Mkdir(name, 0o777)
	case "Remove":
		if name == "." && directory {
			return failure(InvalidArgument, "cannot remove volume root")
		}
		return root.Remove(name)
	case "Rename":
		newName, err := cleanPath(req.NewPath)
		if err != nil {
			return err
		}
		if !directory || name == "." || newName == "." {
			return failure(InvalidArgument, "rename requires paths within a directory volume")
		}
		return root.Rename(name, newName)
	}
	return failure(InvalidArgument, "unknown file operation")
}
