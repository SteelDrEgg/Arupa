# internal/web

`web` is the HTTP layer of the management API: route registration, request
decoding, response encoding, the body limit, the capability gate and the login
endpoints. All behavior behind a handler lives in `internal/admin`.

## Owns

- Route registration (`StartLogin`, `StartConfig`, `StartService`,
  `StartKernel`, `StartAPIFallback`) and `ReservedHTTP()`, the kernel's reserved
  patterns (`/socket.io/`, `/api/`).
- `management(capability, handler)`: authentication (`auth.RequireAuth`), the
  `[API]` capability gate (a disabled capability answers 404 `api.not_found`,
  identical to an unknown path) and a 1 MiB body
  limit (`http.MaxBytesReader`; 413 `request.too_large`).
- Strict JSON decoding (unknown fields rejected, exactly one value;
  400 `request.invalid_json`). Login decoding is lenient and also limited to 1 MiB.
- JSON view types and success messages, which are the client contract.
- The `/api/` catch-all: 404 `api.not_found` for any unmatched `/api/` request,
  including a wrong method on a kernel path.
- Login, logout and check-auth (`auth.invalid_credentials`,
  `auth.unauthenticated`, 405 on a wrong method).

## Does not own

- Configuration, user, group, page, access, network, log and service logic:
  `internal/admin`.
- Error rendering: `netx.WriteErr` maps `*errs.Error` kinds to HTTP statuses.
- Authentication and route access checks: `internal/auth`.

Handlers follow one shape: decode, call `admin`, then `netx.WriteSuccess` or
`netx.WriteErr` (via `fail`).

## Endpoint to admin map

| Endpoint | admin |
| --- | --- |
| `GET /api/user`, `/api/user/{name}` | `Users`, `User` |
| `PUT`, `DELETE /api/user/{name}` | `PutUser`, `DeleteUser` |
| `GET /api/group`, `/api/group/{name}` | `Groups`, `Group` |
| `PUT`, `DELETE /api/group/{name}` | `PutGroup`, `DeleteGroup` |
| `GET /api/page`, `PUT`, `DELETE /api/page/{status}` | `Pages`, `PutPage`, `DeletePage` |
| `GET`, `PUT`, `DELETE /api/access` | `AccessRules`, `PutAccessRule`, `DeleteAccessRule` |
| `GET`, `PATCH /api/network/listen` | `Listen`, `SetListen` |
| `GET`, `PATCH /api/network/tls` | `TLS`, `SetTLS` |
| `GET`, `PATCH /api/log/level` | `LogLevel`, `SetLogLevel` |
| `GET`, `PATCH /api/log/format` | `LogFormat`, `SetLogFormat` |
| `GET /api/service/discovered` | `Discovered` |
| `GET /api/service/running` | `Running` |
| `GET /api/service/detail/{name}` | `ServiceDetail` (`include` validated first, in web) |
| `POST /api/service/start|stop|restart/{name}` | `StartService`, `StopService`, `RestartService` |
| `GET`, `PATCH /api/service/dir` | `ServiceDir`, `SetServiceDir` |
| `GET`, `PATCH /api/service/temp-dir` | `TempDir`, `SetTempDir` |
| `GET`, `PATCH`, `DELETE /api/service/config/{name}` | `ServiceConfig`, `PatchServiceConfig`, `DeleteServiceConfig` |
| `GET`, `PATCH /api/service/params/{name}` | `ServiceParams`, `PatchServiceParams` |
| `GET /api/kernel/version`, `POST /api/kernel/reload` | none (version string, injected reload function) |

## Error codes emitted by web

| Code | Status |
| --- | --- |
| `request.invalid_json` | 400 |
| `request.too_large` | 413 |
| `request.invalid_query` | 400 (`include`) |
| `api.not_found` | 404 (unknown `/api/` path, wrong method, or disabled capability) |
| `auth.invalid_credentials` | 401 |
| `auth.unauthenticated` | 401 (check-auth) |
| `method_not_allowed` | 405 (login, logout, check-auth) |
| `kernel.reload_unavailable` | 503 |

Everything else comes from `admin` (and through it `conf`, `auth`, `service`).
The complete client-facing list is
[API errors](https://docs.arupa.dev/docs/arupa/v0/en/kernel/api-errors);
`api.capability_disabled` no longer exists.

## Implementation notes

- Registration order matters only for the fallback: `StartLogin`, `StartConfig`,
  `StartService`, `StartKernel` and finally `StartAPIFallback` (`/api/`, any
  method) are registered on one `http.ServeMux`; Go's mux picks the most
  specific pattern, so a known path with a wrong method falls through to the
  `/api/` catch-all and answers 404 `api.not_found` (never 405). Only the
  login, logout and check-auth handlers answer 405 themselves.
- `management()` order: `auth.RequireAuth` first (so an unauthenticated
  caller gets 401 even for a disabled capability), then the capability gate
  (`conf.APIEnabled`, read per request), then `http.MaxBytesReader`.
- `GET /api/kernel/version` and `POST /api/kernel/reload` are wrapped in
  `auth.RequireAuth` only; they are not capability-gated and can be
  restricted by `Route.Allow`. Reload errors are the `config.*` codes;
  `kernel.reload_unavailable` (503) when no reload function was injected.
- Service-detail validates `include` before calling `admin`, so a bad query
  is 400 `request.invalid_query` before any scan.
- Reserved paths are exposed through `ReservedHTTP()` and handed to
  `service.NewManager`; the route registry rejects service routes under
  them with `route.reserved`.

### Known front-end issue (service-manager package)

On service endpoints a 404 has two causes: `service.not_found` (unknown
service) and `api.not_found` (unknown endpoint, or a disabled `Service`
capability, which is deliberately indistinguishable). The bundled servicemanager
front-end currently maps every HTTP 404 on service endpoints to "service
management not enabled". It should branch on the `code` field of the error
envelope instead of the status. This is a front-end change, not a kernel one.
