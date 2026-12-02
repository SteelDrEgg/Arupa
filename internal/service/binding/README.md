# arupa/internal/service/binding

`binding.Controller` is the owner-scoped transaction coordinator for
transports and routes. It is the only component allowed to perform operations
spanning both `transport.Registry` and `route.Registry`; neither registry
refers to the other.

## Responsibilities

- Track one binding session per owner (service name): the `spec.BindingOwner`
  state, the content root and inherited listener paths.
- Register and unregister transports and routes for that owner, updating the
  owner's `ServiceRecord` projection and publishing it afterwards.
- Refuse to unregister a transport that a route still uses.
- On `Detach`, remove routes first, then transports, then the session.
- Provide `Scope`, a per-runtime-session guard for Host callbacks.

## Not responsible for

- Route policy (`route`) and transport construction and serving (`transport`).
- Lifecycle decisions (`supervisor`) or the registry/KV write itself (the
  injected `Publisher`).

## Key types and entry points

- `NewController(transports, routes, publish Publisher) *Controller`;
  `Publisher func(spec.BindingOwner)`.
- `Attach(owner, state, root, inherited)`, `Detach(owner)`,
  `Publish(owner, func(*spec.ServiceRecord))`.
- `RegisterTransport`, `UnregisterTransport`, `RegisterRoutes`,
  `UnregisterRoutes` (owner-addressed, used directly by the controller).
- `Scope(owner)` and `(*Scope).Bind(state)`; `Scope` implements
  `spec.ResourceRegistrar`.

## Dependencies

Imports: `internal/errs`, `route`, `spec`, `transport`.

Imported by: `runner`, `supervisor`, and the root package.

## Behavior and invariants

- One mutex serializes all cross-resource mutations and publication. Do not
  call route or transport registries for the same owner behind its back.
- `Scope` is created before the backend starts and bound to the instance with
  `Bind` once it exists. Calls through a `Scope` fail when the owner has no
  session or when the session belongs to a different instance (`scope.state`
  differs), so late callbacks from a terminated backend cannot register
  resources on a replacement of the same name. A `Scope` rejects any `owner`
  argument different from the one it was created for.
- `RegisterRoutes` is a batch: each failing route is reported in
  `RegistrationResult.Failures`, successful ones are kept, and any failure sets
  `Degraded` and marks the instance degraded.
- `Attach` rejects duplicates: a second session for an owner is a conflict.
- `Publish` is how `supervisor` commits the initial projection while
  excluding concurrent mutations; afterwards every successful mutation calls
  the `Publisher` (the root only updates already-registered records).

## Errors

- `service.name_required` (`KindInvalid`, 400): empty owner or nil state in
  `Attach`.
- `service.busy` (`KindConflict`, 409): owner already attached.
- `service.not_found` (`KindNotFound`, 404): no active session for the owner
  or scope.
- `service.invalid_owner` (`KindForbidden`, 403): `Scope` called with another
  owner (routes report the plain text `invalid binding owner`).
- `transport.in_use` (409): unregistering a transport referenced by a route.
- `route.*` and `transport.*` errors from the registries are returned as is.

## Related

- [../route/README.md](../route/README.md), [../transport/README.md](../transport/README.md),
  [../runner/README.md](../runner/README.md), [../supervisor/README.md](../supervisor/README.md),
  [../instance/README.md](../instance/README.md)
- [../README.md](../README.md): service package map
