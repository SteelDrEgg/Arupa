# internal

`internal` contains every package of the Arupa kernel except the `main`
package in [cmd](../cmd/README.md) and the generated SDK in
[servicesdk](../servicesdk/README.md). The kernel is an app-hosting server: it
authenticates users, exposes a management HTTP API, and loads service packages
(`.plg`) of three runtimes (`static`, `wasm`, `grpc`) that serve HTTP and
Socket.IO routes. This page is the map: what each package is for, which way
dependencies point, how a request travels, and how the process starts and
stops.

## Responsibilities

One line per top-level package:

| Package | Purpose |
| --- | --- |
| [errs](errs/README.md) | Unified error model: `Kind` to HTTP status, generic code and CLI exit code; stable dotted codes; details; rendering for HTTP, CLI and logs |
| [access](access/README.md) | Pure value types `User`, `AccessPolicy` and `AccessDecision`; standard library only |
| [netx](netx/README.md) | JSON response and error envelope, method/path pattern matching, global Socket.IO server, self-signed TLS |
| [conf](conf/README.md) | `config.toml` loading, validation, in-memory state, typed getters, atomic and locked updates |
| [logx](logx/README.md) | Builds the `slog` logger from `conf.LogConfig` |
| [auth](auth/README.md) | Sessions, password verification, cookie, `WithUser`, `RequireAuth`, `RouteAccess`, Socket.IO handshake auth |
| [service](service/README.md) | Service system: manager facade plus the subpackages that discover, start, supervise and route to services |
| [admin](admin/README.md) | Application layer of the management API: builds `conf` operations and calls the service manager |
| [web](web/README.md) | HTTP layer of the management API: routes, JSON decoding, capability gate, login endpoints |

Service subpackages (see [service](service/README.md) for details):
`spec`, `catalog`, `supervisor`, `runner`, `instance`, `binding`, `route`,
`transport`, `socketio`, `httprewrite`, `host`, `files`, `registry`,
`adapter/grpc`, `adapter/wasm`, plus [adapter](service/adapter/README.md)
documentation and generator.

## Not responsible for

- Process wiring, flags, signals and the access log: [cmd](../cmd/README.md).
- The service wire contract and generated SDK: [proto](../proto/README.md), [servicesdk](../servicesdk/README.md).
- The packages shipped with the kernel: [services](../services/README.md).

## Dependencies

Allowed direction is downward only; the lists below come from
`go list -f '{{.ImportPath}}: {{join .Imports " "}}' ./...`:

```text
cmd
 ├─► web ─► admin ─► service (root) ─► service/* subpackages
 │            │            │
 │            └────────────┴─► auth ─► conf ─► netx ─► errs
 ├─► logx ─► conf                  └─► access
 └─► service/files, service/spec

level 0  errs, access                  (standard library only)
level 1  netx                          -> errs
level 2  conf                          -> errs, netx
level 3  logx -> conf;  auth -> access, conf, errs, netx
level 4  service/*                     (see below)
level 5  service (root)                -> conf, errs, netx and the subpackages
level 6  admin                         -> auth, conf, errs, netx, service, service/spec
level 7  web                           -> admin, auth, conf, errs, netx, service
level 8  cmd                           -> everything above
```

Inside `service/`: `spec` imports only `access`; `files`, `instance`,
`httprewrite`, `registry` and `host` are low level (`host` -> `files`, `spec`);
`transport` and `route` import `auth`, `errs`, `netx`, `httprewrite`, `spec`
(`route` also imports `transport` and `access`); `binding` -> `route`,
`transport`; `catalog` -> `host`, `spec`; `runner` -> `adapter/*`, `binding`,
`catalog`, `files`, `host`, `instance`; `supervisor` -> `binding`, `catalog`,
`instance`, `runner`. Only the root `service` package imports `conf`;
subpackages never import the root.

Rules: leaf packages (`errs`, `access`) import no kernel package; `web` is the
only package that touches `net/http` routing for the management API; `conf`
knows nothing about auth or services.

## Behavior and invariants

### Request flow (HTTP)

```text
client
  -> logHTTPRequests            cmd/http_log.go: one access record per request
  -> auth.WithUser              authenticates once, stores User in the context
  -> auth.RouteAccess           top-level Route.Allow rules (longest match wins)
  -> http.ServeMux
       /socket.io/              Socket.IO server (namespaces added by services)
       /api/login, logout,
       /api/check-auth          web login handlers
       /api/...                 web handlers: auth.RequireAuth -> [API] capability
                                gate -> 1 MiB body limit -> admin -> conf/service
       /api/ (fallback)         404 api.not_found for any other /api/ request
       /                        service.Manager.ServeHTTP -> route registry
                                -> access policy checks -> transport
                                (static files, HTTP RPC, reverse proxy)
```

- The kernel reserves `/socket.io/` and the whole `/api/` subtree
  (`web.ReservedHTTP`); services cannot register routes there
  (`route.reserved`).
- Service routes are matched by longest pattern; a wrong method on a matched
  pattern yields 405 with `Allow`, no match yields 404. A configured `Pages`
  entry for 401 or 404 turns browser (`GET`, `Accept: text/html`) failures
  into a 303 redirect.
- Management and login request bodies are limited to 1 MiB (413
  `request.too_large`).
- Socket.IO connections authenticate in the handshake
  (`auth.AuthenticateSocketIO`) using the same cookie or `Authorization`
  token as HTTP; per-namespace and per-event policies are enforced by
  `service/socketio`.

### Startup and shutdown

1. `files.ServeHelper`: the process may be the private file helper.
2. Bootstrap logger, then CLI parsing. `-user` mode only writes the user and
   exits.
3. `conf.LoadConfig`: the kernel refuses to start on an invalid `config.toml`;
   all problems go to stderr and the exit code is 2.
4. Configured logger from `conf.GetLog()`.
5. Mux, Socket.IO, login routes, `service.NewManager`, `admin.New` (captures
   the values applied at start for `requires_restart`), management routes,
   kernel routes, API fallback, `LoadConfigured` (auto-start services), then
   the HTTP(S) server.
6. `SIGHUP` reloads the config; `SIGINT`/`SIGTERM` shut the server down
   (5 s grace) and then close the service manager.

### Where things live

- Configuration: `conf` is the only owner. Other packages call getters or
  `conf.Update`; there is no second copy. `Listen`, `TLS` and `Log` apply at
  start; most other settings apply on the next request or scan
  ([conf](conf/README.md)). Writes are atomic and
  serialized across processes with an advisory lock on `<config>.lock`.
  Top-level `SessionTTL` is a Go duration, default 24h, `0` = never expires.
- Errors: `errs.Error` (kind, stable code, field, details, cause). HTTP renders
  the envelope `{success:false, message, code, field?, details?}` through
  `netx.WriteErr`; internal errors are logged, not returned. The CLI prints
  with `errs.Fprint` and exits with `errs.ExitCode` (2 for invalid input or
  configuration, otherwise 1).
- Authentication: sessions are in memory in `auth` (lost on restart), bound to
  the user's password-hash fingerprint; access policy types come from
  `access`; route rules from `conf.GetRouteAllow()`; service policies from
  service registrations.
- Logging: `logx.New`; every boundary adds `component` and `from` attributes.

## Errors

See [errs](errs/README.md) for the model, [API errors](https://docs.arupa.dev/docs/arupa/v0/en/kernel/api-errors)
for the HTTP code table, and each package README for the codes it emits.

## Related

- Package READMEs: [errs](errs/README.md), [access](access/README.md), [netx](netx/README.md), [conf](conf/README.md), [logx](logx/README.md), [auth](auth/README.md), [service](service/README.md), [service/adapter](service/adapter/README.md), [admin](admin/README.md), [web](web/README.md)
- Outside `internal`: [cmd](../cmd/README.md), [proto](../proto/README.md), [servicesdk](../servicesdk/README.md), [services](../services/README.md), [ARCHITECTURE.md](../ARCHITECTURE.md)
- User docs: https://docs.arupa.dev/ ([kernel configuration](https://docs.arupa.dev/docs/arupa/v0/en/kernel/config-kernel), [API errors](https://docs.arupa.dev/docs/arupa/v0/en/kernel/api-errors), [service routing](https://docs.arupa.dev/docs/arupa/v0/en/service/routing))
