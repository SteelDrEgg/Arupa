// Package route owns route validation, conflict policy, matching, access
// checks, rewrite wrapping and request dispatch. It resolves transports but
// does not create or unregister them, and delegates the actual serving of a
// request to the matched transport binding.
package route

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"arupa/internal/errs"
	"arupa/internal/netx"
	"arupa/internal/service/spec"
	"arupa/internal/service/transport"
)

type TransportResolver interface {
	Lookup(owner, id string) (*transport.Binding, bool)
}

type SocketRegistry interface {
	Register(owner, routeID string, declaration spec.SocketIORoute, endpoint spec.Endpoint) error
	Unregister(owner, namespace string)
	RemoveOwner(owner string)
}

// Options configures a Registry.
type Options struct {
	Transports TransportResolver
	Socket     SocketRegistry
	Logger     *slog.Logger
	// ErrorPage returns the local page path configured for an HTTP status
	// code, used to redirect browsers on 401 and 404. Nil disables redirects.
	ErrorPage func(status int) (string, bool)
}

type routeKey struct {
	owner string
	id    string
}

type httpRouteKey struct {
	pattern string
	method  string
}

type binding struct {
	owner     string
	route     spec.Route
	transport *transport.Binding
}

// Registry is the route table used by both the control plane and HTTP data
// plane.
type Registry struct {
	mu         sync.RWMutex
	byID       map[routeKey]*binding
	http       map[httpRouteKey]*binding
	reserved   map[string]string
	transports TransportResolver
	socket     SocketRegistry
	errorPage  func(status int) (string, bool)
	log        *slog.Logger
}

func NewRegistry(opts Options) *Registry {
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	errorPage := opts.ErrorPage
	if errorPage == nil {
		errorPage = func(int) (string, bool) { return "", false }
	}
	return &Registry{
		byID:       make(map[routeKey]*binding),
		http:       make(map[httpRouteKey]*binding),
		reserved:   make(map[string]string),
		transports: opts.Transports,
		socket:     opts.Socket,
		errorPage:  errorPage,
		log:        log.With("component", "kernel", "from", "service_route"),
	}
}

// Reserve claims kernel-owned HTTP patterns. A pattern ending in "/" reserves
// its whole subtree, including the path without the trailing slash; any other
// pattern is reserved exactly.
func (r *Registry) Reserve(owner string, patterns ...string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, pattern := range patterns {
		if err := netx.ValidatePathPattern(pattern); err != nil {
			return errs.Wrap(errs.KindInvalid, spec.CodeRouteInvalid, err, "invalid reserved route")
		}
		if current, ok := r.reserved[pattern]; ok && current != owner {
			return errs.Newf(errs.KindConflict, spec.CodeRouteReserved, "path %q is already reserved by %q", pattern, current)
		}
		for key, current := range r.http {
			if reserves(pattern, key.pattern) {
				return errs.Newf(errs.KindConflict, spec.CodeRouteConflict, "path %q is already owned by service %q", key.pattern, current.owner)
			}
		}
	}
	for _, pattern := range patterns {
		r.reserved[pattern] = owner
	}
	return nil
}

// reserves reports whether the reserved pattern blocks pattern.
func reserves(reserved, pattern string) bool {
	if pattern == reserved {
		return true
	}
	if !strings.HasSuffix(reserved, "/") {
		return false
	}
	return pattern == strings.TrimSuffix(reserved, "/") || strings.HasPrefix(pattern, reserved)
}

// reservedBy returns the reserved pattern and owner blocking pattern. The
// lexicographically smallest match is reported so the result is deterministic.
func (r *Registry) reservedBy(pattern string) (reserved, owner string, ok bool) {
	for candidate, candidateOwner := range r.reserved {
		if !reserves(candidate, pattern) {
			continue
		}
		if !ok || candidate < reserved {
			reserved, owner, ok = candidate, candidateOwner, true
		}
	}
	return reserved, owner, ok
}

func (r *Registry) Register(owner string, declaration spec.Route) error {
	owner = strings.TrimSpace(owner)
	declaration.ID = strings.TrimSpace(declaration.ID)
	declaration.TransportID = strings.TrimSpace(declaration.TransportID)
	if owner == "" {
		return r.reject(owner, declaration, invalid("route owner is required"))
	}
	if declaration.ID == "" {
		return r.reject(owner, declaration, invalid("route id is required"))
	}
	if declaration.TransportID == "" {
		return r.reject(owner, declaration, invalidf("route %q transport is required", declaration.ID))
	}
	if (declaration.HTTP == nil) == (declaration.SocketIO == nil) {
		return r.reject(owner, declaration, invalidf("route %q must contain exactly one route kind", declaration.ID))
	}
	resolved, ok := r.transports.Lookup(owner, declaration.TransportID)
	if !ok {
		return r.reject(owner, declaration, invalidf("transport %q is not registered by service %q", declaration.TransportID, owner))
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	k := routeKey{owner: owner, id: declaration.ID}
	if _, exists := r.byID[k]; exists {
		return r.reject(owner, declaration, errs.Newf(errs.KindConflict, spec.CodeRouteConflict, "route id %q is already registered", declaration.ID))
	}

	prepared := &binding{owner: owner, route: declaration, transport: resolved}
	if declaration.HTTP != nil {
		if err := r.registerHTTPLocked(prepared); err != nil {
			return err
		}
	} else {
		if resolved.Spec().Type != spec.TransportSocketIO {
			return r.reject(owner, declaration, invalidf("socket.io route %q requires a socket.io transport", declaration.ID))
		}
		if r.socket == nil {
			return r.reject(owner, declaration, errs.New(errs.KindInternal, spec.CodeRouteInvalid, "socket.io registry is unavailable"))
		}
		if err := r.socket.Register(owner, declaration.ID, *declaration.SocketIO, resolved.Endpoint()); err != nil {
			return r.reject(owner, declaration, errs.From(err, errs.KindConflict, spec.CodeRouteConflict))
		}
	}
	r.byID[k] = prepared
	return nil
}

func (r *Registry) registerHTTPLocked(prepared *binding) error {
	declaration := *prepared.route.HTTP
	if err := netx.ValidatePathPattern(declaration.Pattern); err != nil {
		return r.reject(prepared.owner, prepared.route,
			errs.Wrap(errs.KindInvalid, spec.CodeRouteInvalid, err, "invalid http route pattern"))
	}
	switch prepared.transport.Spec().Type {
	case spec.TransportHTTP, spec.TransportStatic, spec.TransportProxy:
	default:
		return r.reject(prepared.owner, prepared.route,
			invalidf("http route %q cannot use %s transport", prepared.route.ID, prepared.transport.Spec().Type))
	}
	if declaration.Rewrite != nil {
		rewrite := *declaration.Rewrite
		declaration.Rewrite = &rewrite
		if rewrite.Location && !rewrite.Prefix {
			return r.reject(prepared.owner, prepared.route,
				invalidf("http route %q location rewrite requires prefix rewrite", prepared.route.ID))
		}
	}
	declaration.Method = normalizeMethod(declaration.Method)
	prepared.route.HTTP = &declaration
	if _, owner, reserved := r.reservedBy(declaration.Pattern); reserved {
		return r.rejectConflict(prepared, nil, "", "reserved", owner,
			errs.Newf(errs.KindConflict, spec.CodeRouteReserved, "path %q is reserved by %q", declaration.Pattern, owner))
	}
	if prepared.transport.Spec().Type == spec.TransportStatic {
		if declaration.Method != "" && declaration.Method != http.MethodGet {
			return r.reject(prepared.owner, prepared.route,
				invalidf("static route %q method must be empty (matches all HTTP methods) or GET; got %q",
					prepared.route.ID, declaration.Method))
		}
		if prepared.transport.StaticDirectory() && !strings.HasSuffix(declaration.Pattern, "/") {
			return r.reject(prepared.owner, prepared.route, invalidf("static directory route %q must end with '/'", prepared.route.ID))
		}
		if !prepared.transport.StaticDirectory() && strings.HasSuffix(declaration.Pattern, "/") {
			return r.reject(prepared.owner, prepared.route, invalidf("static file route %q must be exact", prepared.route.ID))
		}
	}

	for key, current := range r.http {
		if key.pattern != declaration.Pattern || current == nil {
			continue
		}
		if current.owner != prepared.owner {
			return r.rejectConflict(prepared, current, key.method, "owner", current.owner,
				errs.Newf(errs.KindConflict, spec.CodeRouteConflict, "path %q is already owned by service %q", declaration.Pattern, current.owner))
		}
		if current.transport.Spec().Type == spec.TransportStatic || prepared.transport.Spec().Type == spec.TransportStatic {
			return r.rejectConflict(prepared, current, key.method, "static", current.owner,
				errs.Newf(errs.KindConflict, spec.CodeRouteConflict, "static and non-static routes conflict at path %q", declaration.Pattern))
		}
		if methodsConflict(key.method, declaration.Method) {
			return r.rejectConflict(prepared, current, key.method, "method", current.owner,
				errs.Newf(errs.KindConflict, spec.CodeRouteConflict, "route %s %q conflicts with route %q",
					formatMethod(declaration.Method), declaration.Pattern, current.route.ID))
		}
	}
	r.http[httpRouteKey{pattern: declaration.Pattern, method: declaration.Method}] = prepared
	return nil
}

func (r *Registry) reject(owner string, declaration spec.Route, err error) error {
	args := []any{
		"service", owner,
		"route", declaration.ID,
		"transport", declaration.TransportID,
	}
	if declaration.HTTP != nil {
		args = append(args,
			"path", declaration.HTTP.Pattern,
			"method", formatMethod(normalizeMethod(declaration.HTTP.Method)),
		)
	} else if declaration.SocketIO != nil {
		args = append(args, "namespace", declaration.SocketIO.Namespace)
	}
	args = append(args, "err", err)
	r.log.Warn("service route registration failed", args...)
	return err
}

func (r *Registry) rejectConflict(
	incoming, current *binding,
	currentMethod, kind, conflictOwner string,
	err error,
) error {
	args := []any{
		"service", incoming.owner,
		"route", incoming.route.ID,
		"transport", incoming.route.TransportID,
		"transport_type", incoming.transport.Spec().Type,
		"path", incoming.route.HTTP.Pattern,
		"method", formatMethod(normalizeMethod(incoming.route.HTTP.Method)),
		"conflict_kind", kind,
		"conflict_service", conflictOwner,
	}
	if current != nil {
		args = append(args,
			"conflict_route", current.route.ID,
			"conflict_method", formatMethod(currentMethod),
			"conflict_transport", current.route.TransportID,
			"conflict_transport_type", current.transport.Spec().Type,
		)
	}
	args = append(args, "err", err)
	r.log.Warn("service route registration conflict", args...)
	return err
}

func (r *Registry) Unregister(owner, id string) error {
	k := routeKey{owner: owner, id: strings.TrimSpace(id)}
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.byID[k]
	if !ok {
		return errs.Newf(errs.KindNotFound, spec.CodeRouteNotFound, "route %q is not registered by service %q", id, owner)
	}
	r.removeLocked(k, current)
	return nil
}

func (r *Registry) RemoveOwner(owner string) {
	r.mu.Lock()
	for k, current := range r.byID {
		if current.owner == owner {
			r.removeLocked(k, current)
		}
	}
	r.mu.Unlock()
	if r.socket != nil {
		r.socket.RemoveOwner(owner)
	}
}

func (r *Registry) removeLocked(k routeKey, current *binding) {
	delete(r.byID, k)
	if current.route.HTTP != nil {
		delete(r.http, httpRouteKey{
			pattern: current.route.HTTP.Pattern,
			method:  normalizeMethod(current.route.HTTP.Method),
		})
		return
	}
	if current.route.SocketIO != nil && r.socket != nil {
		r.socket.Unregister(current.owner, current.route.SocketIO.Namespace)
	}
}

func (r *Registry) UsesTransport(owner, id string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, current := range r.byID {
		if current.owner == owner && current.route.TransportID == id {
			return true
		}
	}
	return false
}

func invalid(message string) *errs.Error {
	return errs.New(errs.KindInvalid, spec.CodeRouteInvalid, message)
}

func invalidf(format string, args ...any) *errs.Error {
	return errs.New(errs.KindInvalid, spec.CodeRouteInvalid, fmt.Sprintf(format, args...))
}
