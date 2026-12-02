# arupa/internal/service/transport

Creates, owns and serves prepared service transports: static files and
directories, HTTP RPC, reverse proxy and the Socket.IO transport marker. A
`Binding` is an immutable prepared transport; the `Registry` stores bindings
per owner and id.

## Responsibilities

- Validate a `spec.Transport` and prepare a `Binding` (`Register`).
- Serve one request through a single entry, `Binding.Serve`, whatever the
  type: `static`, `http` (RPC), `proxy`.
- Build the reverse proxy for `inherited`, `unix` and `tcp` targets and inject
  verified identity headers.
- Close bindings on `Unregister` and `RemoveOwner`.

## Not responsible for

- Routes, matching, access policy and rewrite wrapping (`route`,
  `httprewrite`).
- Knowing whether a transport is referenced (`binding`).
- Socket.IO event delivery (`socketio`); a `socket.io` binding only carries the
  endpoint.

## Key types and entry points

- `Registry`: `NewRegistry`, `Register(owner, spec.Transport, Session)`,
  `Unregister`, `Lookup`, `RemoveOwner`.
- `Session{Endpoint, Root, Inherited}`: only what is needed to prepare.
- `Binding`: `Owner`, `Spec`, `Endpoint`, `StaticDirectory`, `Close`,
  `Serve(w, r, RouteInfo)`.
- `RouteInfo{ID, Pattern}`; `MaxRequestBody = 8 MiB`.
- `NewProxyHandler(target, inherited)`, `InjectVerifiedIdentity(headers,
  user)`.
- Header constants `X-Arupa-User`, `X-Arupa-Group`, `X-Arupa-Authenticated`,
  `X-Forwarded-Prefix`.

## Dependencies

Imports: `internal/auth`, `internal/errs`, `internal/netx`, `httprewrite`,
`spec`.

Imported by: `route`, `binding`, and the root package.

## Behavior and invariants

- Registration key is `(owner, id)`; duplicates are a conflict, and a
  duplicate prepared binding is closed immediately.
- `http` and `socket.io` transports require a service with a connection (WASM
  or gRPC), so static services cannot declare them.
- Static sources must be relative to the package `Content` root, must not
  escape it and must exist. File sources are served with `ServeContent`,
  directories with `http.FileServer`; both use `httprewrite.ResponseWriter`
  for `Location` rewriting.
- HTTP RPC reads at most 8 MiB (`400` on read failure, `413` over the limit),
  passes headers with verified identity and `X-Forwarded-Prefix`, uses the
  endpoint's `CallContext`, and answers `502` when the service fails. Response
  headers get `Location` rewriting. An unauthenticated user is passed as nil.
- Proxy: scheme `http`/`https`; `inherited` resolves the address from the
  session's inherited listeners (default id `proxy`) and dials a Unix socket;
  `unix` needs an absolute path; `tcp` needs an address. End-to-end headers,
  including `Cookie` and `Authorization`, are preserved; caller-supplied
  identity headers are always deleted and replaced (`X-Arupa-Authenticated`
  true/false, user, one `X-Arupa-Group` per group). The original `Host` is
  kept. Upstream failures answer `502`. `Close` closes idle connections.
- Removing an owner closes all its bindings; the registry never decides if a
  binding is still used.

## Errors

- `transport.invalid` (`KindInvalid`, 400): missing owner or id, unsupported
  type, bad static source or proxy settings, runtime transport without a
  service connection.
- `transport.conflict` (`KindConflict`, 409): duplicate id.
- `transport.not_found` (`KindNotFound`, 404): unregistering an unknown id.
- `transport.in_use` is raised by `binding`, not here.

## Related

- [../route/README.md](../route/README.md), [../binding/README.md](../binding/README.md),
  [../httprewrite/README.md](../httprewrite/README.md), [../runner/README.md](../runner/README.md)
- [../README.md](../README.md): service package map
