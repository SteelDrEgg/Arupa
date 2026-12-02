# internal/netx

`netx` is the kernel's small HTTP and network toolbox: the JSON response and
error envelope, route-pattern parsing and matching, the global Socket.IO
server, and an in-memory self-signed TLS configuration. It depends only on
`internal/errs` so that almost every other package can use it.

## Responsibilities

- Response writers (`responses.go`): `WriteJSON`, `WriteSuccess`,
  `WriteAuthSuccess[WithToken]`, `WriteErr`, `WriteError`,
  `WriteMethodNotAllowed`, `WriteNotFound`, `WriteBadRequest`,
  `WritePayloadTooLarge`.
- The envelopes: `APIResponse{success, message, data}`, `AuthResponse`, and
  `ErrorResponse{success:false, message, code, field?, details?}` with
  `ErrorDetail{code, message, field?, line?, column?}`.
- Pattern language shared by `Route.Allow` and service routes (`path.go`):
  `ParseMethodPathPattern`, `FormatMethodPathPattern`, `MatchMethodPathPattern`,
  `MethodMatchRank`, `ValidatePathPattern`, `MatchPathPattern`, with
  `RootPathExact` / `RootPathSubtree`.
- Socket.IO wrapper (`socket.io.go`): `Socket` (`Initialize`, `AddNamespace`,
  `GetNamespace`, `Handler`), `Namespace`, and the singleton `GetGlobalServer`.
- `NewSelfSignedTLSConfig` (`tls.go`).
- `HandleSafe`: `mux.Handle` that returns an error instead of panicking on a
  duplicate pattern.
- Request helpers: `WantsHTMLPage`, `RequestPathMatches`.

## Not responsible for

- Deciding which status an error has: `errs.Kind` does ([internal/errs](../errs/README.md)).
- Authentication of Socket.IO clients or HTTP requests: [internal/auth](../auth/README.md).
- Registering routes or namespaces for services: [internal/service](../service/README.md).

## Dependencies

Imports `internal/errs`, the standard library and the `zishang520/socket.io`
packages. Imported by `conf`, `auth`, `admin`, `web`, `service` (root, `route`,
`socketio`, `transport`) and `cmd`.

## Behavior and invariants

- Error envelope: `WriteErr` renders an `*errs.Error` with the status of its
  `Kind`. Details carry code, message, field, line and column, never a file
  name or `Cause`. Internal errors are logged (`component=kernel`,
  `from=http`) and answered with the message `internal error`; no field or
  details are returned for them. Non-`errs` errors use the caller's fallback
  kind.
- `WriteError(w, status, message, err)` logs `err` only for status >= 500 and
  never sends it.
- Path patterns are exact unless they end in `/`, which selects that subtree;
  `/*` is rejected. `/` matches only the root unless `RootPathSubtree` is used
  (static mounts).
- Method patterns are `/path` (any method) or `METHOD:/path` with an uppercase
  HTTP token; `GET` also matches `HEAD`; among equal-length paths an exact
  method outranks a method-less rule.
- `WantsHTMLPage` is true only for `GET` requests outside `/api` whose `Accept`
  is empty or contains `text/html`; `auth.RequireAuth` uses it to redirect to
  the configured 401 page.
- The Socket.IO server uses path `/socket.io`, polling and WebSocket
  transports and a 10 MB buffer limit. `AddNamespace` is idempotent.
- The TLS certificate is ECDSA P-256 for `localhost`, `127.0.0.1` and `::1`,
  valid one year, minimum TLS 1.2, regenerated at every process start and
  never written to disk.

## Errors

`netx` produces no error codes of its own; helpers such as `WriteNotFound`
use the generic code of the kind (`not_found`, `method_not_allowed`,
`invalid`, `too_large`). `HandleSafe` and the TLS function return plain
errors.

## Related

- [internal/errs](../errs/README.md), [internal/auth](../auth/README.md), [internal/web](../web/README.md)
- [API errors](https://docs.arupa.dev/docs/arupa/v0/en/kernel/api-errors): envelope and error codes
