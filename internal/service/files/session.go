package files

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
)

type endpoint interface {
	do(Request) Reply
	close() error
}
type localEndpoint struct{ *backend }

func (e localEndpoint) close() error { e.backend.close(); return nil }

type endpointRef struct {
	endpoint endpoint
	active   int
}
type handle struct {
	endpoint *endpointRef
	id       uint64
}

// Session belongs to exactly one runtime incarnation. Config is consulted for
// new opens and path operations; existing handles retain their endpoint.
type Session struct {
	life                               sync.RWMutex
	mu                                 sync.Mutex
	closed                             atomic.Bool
	closeMu                            sync.Mutex
	closing                            *closeAttempt
	config                             func() (map[string]string, string)
	source, tempBase, content, tempDir string
	endpoints                          map[string]*endpointRef
	handles                            map[string]handle
	opening                            int
	sequence                           uint64
	prefix                             string
}

func NewSession(config func() (map[string]string, string), tempBase string) *Session {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		panic(err)
	}
	return &Session{config: config, tempBase: tempBase, endpoints: make(map[string]*endpointRef), handles: make(map[string]handle), prefix: hex.EncodeToString(nonce[:])}
}

// SetContent is called before Register, after the package has been loaded.
func (s *Session) SetContent(source string) { s.mu.Lock(); defer s.mu.Unlock(); s.source = source }

type closeAttempt struct {
	done chan struct{}
	err  error
}

// Revoke rejects new calls immediately, including while old disk IO is slow.
func (s *Session) Revoke()      { s.closed.Store(true) }
func (s *Session) Close() error { return s.CloseContext(context.Background()) }

func (s *Session) CloseContext(ctx context.Context) error {
	s.Revoke()
	s.closeMu.Lock()
	attempt := s.closing
	retry := attempt == nil
	if attempt != nil {
		select {
		case <-attempt.done:
			retry = attempt.err != nil
		default:
		}
	}
	if retry {
		attempt = &closeAttempt{done: make(chan struct{})}
		s.closing = attempt
		go func() { attempt.err = s.cleanup(); close(attempt.done) }()
	}
	s.closeMu.Unlock()
	select {
	case <-attempt.done:
		return attempt.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Session) cleanup() error {
	s.life.Lock()
	defer s.life.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	var first error
	for key, ep := range s.endpoints {
		if err := ep.endpoint.close(); err != nil && first == nil {
			first = err
		}
		delete(s.endpoints, key)
	}
	clear(s.handles)
	if s.tempDir != "" {
		if err := os.RemoveAll(s.tempDir); err != nil && first == nil {
			first = err
		}
		if first == nil {
			s.tempDir = ""
		}
	}
	return first
}

func (s *Session) Do(ctx context.Context, req Request) Reply {
	if s.closed.Load() {
		return Reply{Error: failure(Closed, "service file session is closed")}
	}
	s.life.RLock()
	defer s.life.RUnlock()
	if len(req.Data) > MaxChunk || req.Length > MaxChunk {
		return Reply{Error: failure(TooLarge, "file chunk exceeds 1 MiB")}
	}
	if len(req.Path) > 4096 || len(req.NewPath) > 4096 || len(req.After) > 4096 {
		return Reply{Error: failure(TooLarge, "path exceeds 4096 bytes")}
	}
	if err := ctx.Err(); err != nil {
		return Reply{Error: fileError(err)}
	}
	s.mu.Lock()
	if s.closed.Load() {
		s.mu.Unlock()
		return Reply{Error: failure(Closed, "service file session is closed")}
	}
	if req.Handle != "" || req.Op == "ReadFile" || req.Op == "WriteFile" || req.Op == "CloseFile" || req.Op == "StatFile" || req.Op == "ResizeFile" || req.Op == "SyncFile" {
		h, ok := s.handles[req.Handle]
		if req.Op == "CloseFile" {
			delete(s.handles, req.Handle)
		}
		if ok {
			h.endpoint.active++
		}
		s.mu.Unlock()
		if !ok {
			return Reply{Error: failure(Closed, "file handle is closed or invalid")}
		}
		req.ID = h.id
		reply := h.endpoint.endpoint.do(req)
		s.mu.Lock()
		h.endpoint.active--
		s.mu.Unlock()
		return reply
	}
	s.mu.Unlock()
	volumes, user := s.config()
	if req.Op == "ListVolumes" {
		names := make([]string, 0, len(volumes))
		for name := range volumes {
			if name != "" {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		return Reply{Names: names}
	}
	if req.Volume != "" {
		root, ok := volumes[req.Volume]
		if !ok || root == "" {
			return Reply{Error: failure(PermissionDenied, "volume is not available to this service")}
		}
		req.Root = root
	}
	if _, err := cleanPath(req.Path); err != nil {
		return Reply{Error: fileError(err)}
	}
	if req.Op == "OpenFile" {
		if _, _, _, _, err := flagsForMode(req.Mode); err != nil {
			return Reply{Error: fileError(err)}
		}
	}
	s.mu.Lock()
	if req.Op == "OpenFile" && len(s.handles)+s.opening >= MaxHandles {
		s.mu.Unlock()
		return Reply{Error: failure(ResourceExhausted, "too many open files")}
	}
	ep, err := s.getEndpoint(user, req.Volume == "")
	if err != nil {
		s.mu.Unlock()
		return Reply{Error: fileError(err)}
	}
	if req.Volume == "" {
		req.Content = true
		req.Root = s.content
	}
	ep.active++
	if req.Op == "OpenFile" {
		s.opening++
	}
	s.mu.Unlock()
	reply := ep.endpoint.do(req)
	s.mu.Lock()
	defer s.mu.Unlock()
	ep.active--
	if req.Op == "OpenFile" {
		s.opening--
		if reply.Error == nil {
			s.sequence++
			reply.Handle = fmt.Sprintf("%s-%x", s.prefix, s.sequence)
			s.handles[reply.Handle] = handle{ep, reply.ID}
		}
	}
	return reply
}

// Called with mu held. Old identity endpoints stay alive while their handles do.
func (s *Session) getEndpoint(user string, content bool) (*endpointRef, error) {
	id, err := resolveIdentity(user)
	if err != nil {
		return nil, err
	}
	if content {
		if err := s.prepareContent(id); err != nil {
			return nil, err
		}
	}
	key := id.key
	if content {
		key += ":content"
	}
	if ep := s.endpoints[key]; ep != nil {
		return ep, nil
	}
	for oldKey, ref := range s.endpoints {
		if ref.active != 0 {
			continue
		}
		used := false
		for _, h := range s.handles {
			if h.endpoint == ref {
				used = true
				break
			}
		}
		if !used {
			ref.endpoint.close()
			delete(s.endpoints, oldKey)
		}
	}
	if len(s.endpoints) >= MaxHandles {
		return nil, failure(ResourceExhausted, "too many file access identities")
	}
	var ep endpoint
	if id.local {
		ep = localEndpoint{newBackend()}
	} else {
		helperContent := ""
		if content {
			helperContent = s.content
		}
		ep, err = startHelper(id, helperContent)
		if err != nil {
			return nil, err
		}
	}
	ref := &endpointRef{endpoint: ep}
	s.endpoints[key] = ref
	return ref, nil
}

func (s *Session) prepareContent(id identity) error {
	if s.content != "" {
		return nil
	}
	if s.source == "" {
		return failure(Closed, "Content is not ready")
	}
	if s.tempBase != "" {
		if err := os.MkdirAll(s.tempBase, 0o755); err != nil {
			return err
		}
	}
	temp, err := os.MkdirTemp(s.tempBase, "content-*")
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(temp)
		}
	}()
	destination := filepath.Join(temp, "Content")
	if err := copyContent(s.source, destination, id); err != nil {
		return err
	}
	s.tempDir = temp
	s.content = destination
	ok = true
	return nil
}

func copyContent(source, destination string, id identity) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return failure(Unsupported, "Content root must be a directory")
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	opened, err := root.Stat(".")
	if err != nil {
		return err
	}
	if !os.SameFile(info, opened) {
		return failure(PermissionDenied, "Content root changed while opening")
	}
	return copyContentDirectory(root, ".", destination, id)
}

func copyContentDirectory(root *os.Root, name, target string, id identity) error {
	if err := os.Mkdir(target, 0o700); err != nil {
		return err
	}
	if err := ownContent(target, id); err != nil {
		return err
	}
	dir, err := root.OpenFile(name, os.O_RDONLY|nonblockFlag(), 0)
	if err != nil {
		return err
	}
	defer dir.Close()
	for {
		entries, err := dir.ReadDir(256)
		for _, entry := range entries {
			child := filepath.Join(name, entry.Name())
			destination := filepath.Join(target, entry.Name())
			if entry.Type()&os.ModeSymlink != 0 {
				return failure(Unsupported, "Content cannot contain symbolic links")
			}
			if entry.IsDir() {
				if err := copyContentDirectory(root, child, destination, id); err != nil {
					return err
				}
			} else {
				if !entry.Type().IsRegular() {
					return failure(Unsupported, "Content only supports regular files and directories")
				}
				if err := copyContentFile(root, child, destination); err != nil {
					return err
				}
				if err := ownContent(destination, id); err != nil {
					return err
				}
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func copyContentFile(root *os.Root, name, target string) error {
	source, err := root.OpenFile(name, os.O_RDONLY|nonblockFlag(), 0)
	if err != nil {
		return err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return failure(Unsupported, "Content only supports regular files")
	}
	destination, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(destination, source)
	closeErr := destination.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
