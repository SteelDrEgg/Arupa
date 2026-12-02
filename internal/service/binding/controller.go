// Package binding coordinates owner-scoped transport and route registration.
//
// This is the only component allowed to perform operations spanning both
// registries. Individual registries remain independent and have no back
// references to each other.
package binding

import (
	"maps"
	"strings"
	"sync"

	"arupa/internal/errs"
	"arupa/internal/service/route"
	"arupa/internal/service/spec"
	"arupa/internal/service/transport"
)

type ownerSession struct {
	owner     spec.BindingOwner
	root      string
	inherited map[string]string
}

type Publisher func(spec.BindingOwner)

// Controller is the service binding control plane.
type Controller struct {
	mu         sync.Mutex
	sessions   map[string]ownerSession
	transports *transport.Registry
	routes     *route.Registry
	publish    Publisher
}

func NewController(transports *transport.Registry, routes *route.Registry, publish Publisher) *Controller {
	return &Controller{
		sessions:   make(map[string]ownerSession),
		transports: transports,
		routes:     routes,
		publish:    publish,
	}
}

func (c *Controller) Attach(owner string, state spec.BindingOwner, root string, inherited map[string]string) error {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return errs.New(errs.KindInvalid, spec.CodeNameRequired, "service owner is required")
	}
	if state == nil {
		return errs.New(errs.KindInvalid, spec.CodeNameRequired, "service owner state is required")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.sessions[owner]; exists {
		return errs.Newf(errs.KindConflict, spec.CodeBusy, "service %q already has an active binding session", owner)
	}
	c.sessions[owner] = ownerSession{
		owner: state, root: root, inherited: maps.Clone(inherited),
	}
	return nil
}

// Detach explicitly releases routes before their transports and then removes
// the owner session. Individual transport unregister never cascades to routes.
func (c *Controller) Detach(owner string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.routes.RemoveOwner(owner)
	c.transports.RemoveOwner(owner)
	delete(c.sessions, owner)
}

// Publish commits the initial projection while excluding concurrent binding
// mutations. Later mutations can then safely update the published record.
func (c *Controller) Publish(owner string, publish func(*spec.ServiceRecord)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if session, ok := c.sessions[owner]; ok {
		publish(session.owner.SnapshotRecord())
	}
}

func (c *Controller) RegisterTransport(owner string, declaration spec.Transport) error {
	return c.registerTransport(owner, declaration, nil)
}

func (c *Controller) registerTransport(owner string, declaration spec.Transport, scope *Scope) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	session, ok := c.sessions[owner]
	if !ok || scope != nil && (scope.state == nil || scope.state != session.owner) {
		return errNoSession(owner)
	}
	if err := c.transports.Register(owner, declaration, transport.Session{
		Endpoint: session.owner, Root: session.root, Inherited: session.inherited,
	}); err != nil {
		return err
	}
	session.owner.AddTransport(declaration)
	c.publishOwner(session.owner)
	return nil
}

func (c *Controller) UnregisterTransport(owner, id string) error {
	return c.unregisterTransport(owner, id, nil)
}

func (c *Controller) unregisterTransport(owner string, id string, scope *Scope) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	session, ok := c.sessions[owner]
	if !ok || scope != nil && (scope.state == nil || scope.state != session.owner) {
		return errNoSession(owner)
	}
	if c.routes.UsesTransport(owner, strings.TrimSpace(id)) {
		return errs.Newf(errs.KindConflict, spec.CodeTransportInUse,
			"transport is still referenced by a route: %q", strings.TrimSpace(id))
	}
	if err := c.transports.Unregister(owner, id); err != nil {
		return err
	}
	session.owner.RemoveTransport(strings.TrimSpace(id))
	c.publishOwner(session.owner)
	return nil
}

func (c *Controller) RegisterRoutes(owner string, declarations []spec.Route) spec.RegistrationResult {
	return c.registerRoutes(owner, declarations, nil)
}

func (c *Controller) registerRoutes(owner string, declarations []spec.Route, scope *Scope) spec.RegistrationResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	session, ok := c.sessions[owner]
	if !ok || scope != nil && (scope.state == nil || scope.state != session.owner) {
		return spec.RegistrationResult{
			Degraded: true,
			Error:    errNoSession(owner).Error(),
		}
	}
	result := spec.RegistrationResult{}
	for _, declaration := range declarations {
		if err := c.routes.Register(owner, declaration); err != nil {
			result.Failures = append(result.Failures, spec.RegistrationFailure{
				ID: declaration.ID, Error: err.Error(),
			})
			result.Degraded = true
			continue
		}
		result.Registered = append(result.Registered, declaration.ID)
		session.owner.AddRoute(declaration)
	}
	if result.Degraded {
		session.owner.MarkDegraded()
	}
	c.publishOwner(session.owner)
	return result
}

func (c *Controller) UnregisterRoutes(owner string, ids []string) spec.RegistrationResult {
	return c.unregisterRoutes(owner, ids, nil)
}

func (c *Controller) unregisterRoutes(owner string, ids []string, scope *Scope) spec.RegistrationResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	session, ok := c.sessions[owner]
	if !ok || scope != nil && (scope.state == nil || scope.state != session.owner) {
		return spec.RegistrationResult{Error: errNoSession(owner).Error()}
	}
	result := spec.RegistrationResult{}
	for _, id := range ids {
		if err := c.routes.Unregister(owner, id); err != nil {
			result.Failures = append(result.Failures, spec.RegistrationFailure{
				ID: id, Error: err.Error(),
			})
			continue
		}
		result.Registered = append(result.Registered, id)
		session.owner.RemoveRoute(strings.TrimSpace(id))
	}
	c.publishOwner(session.owner)
	return result
}

func (c *Controller) publishOwner(owner spec.BindingOwner) {
	if c.publish != nil && owner != nil {
		c.publish(owner)
	}
}

// Scope binds Host resource calls to one runtime session. Late callbacks from
// a terminated backend cannot register resources on a replacement of its name.
type Scope struct {
	controller *Controller
	owner      string
	state      spec.BindingOwner // protected by controller.mu
}

func (c *Controller) Scope(owner string) *Scope { return &Scope{controller: c, owner: owner} }
func (s *Scope) Bind(state spec.BindingOwner) {
	s.controller.mu.Lock()
	defer s.controller.mu.Unlock()
	s.state = state
}
func (s *Scope) RegisterTransport(owner string, declaration spec.Transport) error {
	if owner != s.owner {
		return errInvalidOwner()
	}
	return s.controller.registerTransport(owner, declaration, s)
}
func (s *Scope) UnregisterTransport(owner, id string) error {
	if owner != s.owner {
		return errInvalidOwner()
	}
	return s.controller.unregisterTransport(owner, id, s)
}
func (s *Scope) RegisterRoutes(owner string, declarations []spec.Route) spec.RegistrationResult {
	if owner != s.owner {
		return spec.RegistrationResult{Error: "invalid binding owner", Degraded: true}
	}
	return s.controller.registerRoutes(owner, declarations, s)
}
func (s *Scope) UnregisterRoutes(owner string, ids []string) spec.RegistrationResult {
	if owner != s.owner {
		return spec.RegistrationResult{Error: "invalid binding owner"}
	}
	return s.controller.unregisterRoutes(owner, ids, s)
}

func errNoSession(owner string) *errs.Error {
	return errs.Newf(errs.KindNotFound, spec.CodeNotFound, "service %q has no active session", owner)
}

func errInvalidOwner() *errs.Error {
	return errs.New(errs.KindForbidden, spec.CodeInvalidOwner, "invalid binding owner")
}
