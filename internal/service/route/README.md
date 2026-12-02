# arupa/internal/service/route

The route table and HTTP data-plane dispatcher. It validates route
declarations, applies the conflict and reserved-path policy, matches requests
to the longest pattern, checks access, applies rewrite wrapping and hands the
request to the matched transport binding.

## Responsibilities

- Validate and register HTTP and Socket.IO routes per owner.
- Reserve kernel-owned HTTP patterns (`Reserve`).
- Match requests (`ServeHTTP`): longest pattern wins, then method, then
  wildcard method; `405` with `Allow` when only other methods exist; `404`
  otherwise.
- Check service-level and route-level access before dispatch.
- Wrap dispatch with `httprewrite.Handler` and call `transport.Binding.Serve`.
- Remove an owner's routes (`RemoveOwner`) and report transport usage
  (`UsesTransport`).

## Not responsible for

- Creating or closing transports (`transport`); the registry only resolves
  them through `TransportResolver`.
- Coordinating routes with transports or the service record (`binding`).
- Socket.IO event dispatch (`socketio`); socket routes are forwarded to an
  injected `SocketRegistry`.

## Key types and entry points

- `NewRegistry(Options{Transports, Socket, Logger, ErrorPage})`.
- `TransportResolver` (`Lookup(owner, id)`), `SocketRegistry` (`Register`,
  `Unregister`, `RemoveOwner`; satisfied by `socketio.Bridge`).
- `Register(owner, spec.Route)`, `Unregister(owner, id)`,
  `RemoveOwner(owner)`, `UsesTransport(owner, id)`.
- `Reserve(owner, patterns...)`.
- `ServeHTTP(w, r)`: used as the service fallback of the kernel mux.

## Dependencies

Imports: `internal/access`, `internal/auth`, `internal/errs`, `internal/netx`,
`httprewrite`, `spec`, `transport`.

Imported by: `binding` and the root package. It does not import `socketio`
(interface only) or `binding`.

## Behavior and invariants

- Reserved patterns: one ending in `/` reserves its whole subtree including
  the path without the slash (`/api/` blocks `/api`, `/api/` and `/api/x`);
  any other pattern is reserved exactly. `Reserve` itself fails if an existing
  route already falls under the pattern. The root package reserves with owner
  `"kernel"`.
- A route has exactly one of `HTTP` / `SocketIO`, a non-empty id and a
  transport registered by the same owner. Route ids are unique per owner.
- HTTP rules: a pattern path cannot be shared by different owners (even for
  different methods); within an owner, a static and a non-static route cannot
  share a path; methods conflict when equal or when either is the wildcard
  (empty). Method names are normalized to upper case.
- Static transport rules: method empty or `GET`; a directory source needs a
  pattern ending in `/`, a file source needs an exact pattern.
- Rewrite: `location` requires `prefix`. Rewriting runs after matching and
  access checks, which use the external path.
- Matching (`netx.MatchPathPattern`): a pattern ending in `/` matches its
  subtree, any other pattern matches exactly. The root pattern `/` is a
  subtree only for proxy and static-directory routes; for other routes it
  matches only `/`.
- Access order: the service-level policy (`Endpoint.AccessPolicy`, live
  configuration), then the route's `Access`. An unauthenticated HTML request is
  redirected to the configured 401 error page (303); 404 uses the 404 page.
- Socket.IO routes require a `socket.io` transport; the namespace conflict is
  raised by the socket registry and surfaced as `route.conflict`.
- A single `RWMutex` protects tables. Conflicts are logged with the
  incoming and existing route details.

## Routing engine notes

- Exact and prefix routes coexist; the longest matching pattern wins.
  Same-path static and non-static registrations are rejected as a conflict,
  so there is no tie-break between them.
- The empty method is a wildcard and conflicts with every method.
- Proxy requests keep end-to-end headers including `Cookie` and
  `Authorization`; the reverse proxy manages hop-by-hop headers. Caller
  supplied `X-Arupa-*` headers are always stripped and `transport` injects
  `X-Arupa-Authenticated`, `X-Arupa-User` and one `X-Arupa-Group` per group.
  HTTP RPC dispatch also receives identity headers and `X-Forwarded-Prefix`.
- The kernel registers its reserved patterns with owner `"kernel"`; see
  `Reserve` above.

## Errors

- `route.invalid` (`KindInvalid`, 400): missing fields, bad pattern, wrong
  transport type, rewrite or static-method rules, missing transport.
- `route.conflict` (`KindConflict`, 409): other owner, static/non-static,
  method conflict, duplicate id, namespace owned elsewhere.
- `route.reserved` (`KindConflict`, 409): pattern is or lies under a reserved
  path.
- `route.not_found` (`KindNotFound`, 404): unregistering an unknown route.
- `route.invalid` with `KindInternal` when the socket registry is unavailable.

## Related

- [../binding/README.md](../binding/README.md), [../transport/README.md](../transport/README.md),
  [../socketio/README.md](../socketio/README.md), [../httprewrite/README.md](../httprewrite/README.md)
- User-facing routing contract:
  [routing](https://docs.arupa.dev/docs/arupa/v0/en/service/routing)
