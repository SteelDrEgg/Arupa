# arupa/internal/service/socketio

The Socket.IO data-plane bridge. It attaches service-declared namespaces and
events to the kernel's global Socket.IO server, authorizes connections and
events, forwards events to the owning service and applies the service's emit
instructions.

## Responsibilities

- Own namespace-to-service ownership (`Register`, `Unregister`,
  `RemoveOwner`).
- Install per-namespace middleware (access check at connect) and handlers
  (any event, disconnect) once per namespace.
- Dispatch declared events to `Conn.HandleSocketEvent` and apply returned
  `EmitInstruction`s.
- Provide `Emit` for services (`host.API` uses it as the `spec.Emitter`).

## Not responsible for

- Route validation or conflict policy beyond namespace ownership (`route`).
- Creating the Socket.IO server or authenticating sockets (`netx`, `auth`).
- Lifecycle or transport registration (`binding`, `transport`).

## Key types and entry points

- `New(*netx.Socket, *slog.Logger) *Bridge`.
- `(*Bridge).Register(serviceName, routeID, spec.SocketIORoute,
  spec.Endpoint) error`, `Unregister(serviceName, namespace)`,
  `RemoveOwner(serviceName)`, `Emit(spec.EmitInstruction) error`.

`Bridge` satisfies `route.SocketRegistry` and `spec.Emitter`.

## Dependencies

Imports: `internal/access`, `internal/auth`, `internal/netx`,
`internal/service/spec`, the `socket.io` server library.

Imported by: the root `internal/service` package only (construction). It does
not import `route` or `transport`.

## Behavior and invariants

- A namespace has at most one owner at a time; a second service gets an error
  until the first is unregistered. Handlers are installed once and survive
  ownership changes (namespaces are never removed from the server).
- Releasing ownership disconnects the namespace's sockets
  (`DisconnectSockets(false)`).
- Access is evaluated in layers: service-level policy, route policy, and for
  events a per-event `EventAccess` policy. At connect a denial rejects the
  connection with `Unauthorized`/`Forbidden`; for events the client receives an
  `error` event `{code: UNAUTHORIZED|FORBIDDEN, message, event}`.
- Only events listed in `Events` reach the service; others are ignored
  (logged at debug). `disconnect` is forwarded only if declared and uses the
  owner that accepted the socket, even if ownership changed later.
- Event payload is the JSON array of the event arguments after the name.
  Emit payloads are a JSON array; an optional `Target` selects a room/socket
  via `EmitTo`.
- Service handlers run with `Endpoint.EventContext()`, so they stop when the
  instance is cancelled. Handler errors are logged and no emits are applied.
- The registry mutex guards ownership; service calls are made outside it.

## Errors

Plain `error` values (not `*errs.Error`): empty namespace, missing service
connection, namespace already owned. `route.Registry` wraps these as
`route.conflict` (`KindConflict`, 409).

## Related

- [../route/README.md](../route/README.md), [../host/README.md](../host/README.md),
  [../spec/README.md](../spec/README.md), [../README.md](../README.md)
- [../README.md](../README.md): service package map
