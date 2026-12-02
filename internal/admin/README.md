# internal/admin

`admin` is the application service layer of the management API. The HTTP
handlers in `internal/web` decode a request, call one `Admin` method, and
encode the result; everything in between lives here.

## Owns

- Building `conf` operations (JSON-pointer paths) and calling `conf.Update`
  for users, groups, pages, access rules, listen/TLS, log level/format, service
  directory/temp directory, service config and service params.
- Creating the service and temp directories.
- Rescanning the service directory after a service-directory change.
- `auth.NewUser` for user create/replace (sessions are revoked by `auth`).
- Page validation through `conf.ValidatePage` / `conf.ValidatePageStatus`.
- Starting, stopping and restarting services through the service manager.
- `requires_restart` computation: against the `Applied` values captured at
  process start (listen, TLS, log level/format) and
  `Services.TempDirRequiresRestart` (temp directory).
- Sorting list results and normalising trimmed input.
- The error codes below.

## Does not own

- HTTP decoding, response views, status codes, headers, the body limit, the
  capability gate, authentication: `internal/web`, `internal/auth`, `internal/netx`.
- Config validation and persistence: `internal/conf`.
- Service lifecycle: `internal/service`.

## API

```go
type Services interface { Scan; Entries; Running; Start; Stop; Restart; TempDirRequiresRestart }
type Applied struct { Listen string; TLS bool; Log conf.LogConfig }
type Setting[T any] struct { Value T; RequiresRestart bool }
func New(Services, Applied) *Admin
```

Methods return `error` values that are always `*errs.Error`; errors from `conf`,
`auth` and `service` pass through unchanged.

| Area | Methods |
| --- | --- |
| Users | `Users`, `User`, `PutUser`, `DeleteUser` |
| Groups | `Groups`, `Group`, `PutGroup`, `DeleteGroup` |
| Pages | `Pages`, `PutPage`, `DeletePage` |
| Access | `AccessRules`, `PutAccessRule`, `DeleteAccessRule` |
| Network | `Listen`, `SetListen`, `TLS`, `SetTLS` |
| Log | `LogLevel`, `SetLogLevel`, `LogFormat`, `SetLogFormat` |
| Services | `Discovered`, `Running`, `ServiceDetail`, `StartService`, `StopService`, `RestartService` |
| Service config | `ServiceDir`, `SetServiceDir`, `TempDir`, `SetTempDir`, `ServiceConfig`, `PatchServiceConfig`, `DeleteServiceConfig`, `ServiceParams`, `PatchServiceParams` |

## Side-effect ordering

- `SetServiceDir`: validate non-empty, create the directory, persist
  `ServiceDir`, rescan. A directory that cannot be created is never persisted;
  a failed scan leaves the new directory persisted and returns the scan error.
- `SetTempDir`: validate, create the directory, persist.
- `Discovered`, `ServiceDetail`: scan, then read entries.
- `PutUser`: validate, hash and persist (`auth.NewUser`), read groups.
- `PutAccessRule`: groups presence, then pattern validation, then persist.
- `PutPage`: `conf.ValidatePage`, then persist.
- `PatchServiceConfig` and `PatchServiceParams`: all operations in one
  `conf.Update` transaction; params removals come before sets. Empty patches
  fail before any write.
- Deleting a user, group, page, access rule or service config is a plain
  `conf.Update(Remove)`; unknown entries are not an error and nothing cascades.

## Error codes emitted

| Code | Kind (HTTP) | Where |
| --- | --- | --- |
| `request.missing_field` | invalid (400) | required name/password/users/groups/listen/tls/level/format/service_dir/temp_dir is empty; `Field` names it |
| `request.empty_patch` | invalid (400) | service config or params patch without operations |
| `user.not_found`, `group.not_found` | not found (404) | `User`, `Group` |
| `access.invalid_pattern` | invalid (400) | bad method/path (`Field` is `path`) |
| `service.dir_invalid` | invalid (400) | directory cannot be created; path-free message, OS error in `Cause` |
| `service.name_required` | invalid (400) | empty service name |
| `service.not_found` | not found (404) | `ServiceDetail` |
| `service.scan_failed` | internal (500) | scan failed without an errs error |
| `service.start_failed`, `service.stop_failed` | failed (502) | fallback for non-errs errors from the manager |

The `route.*` and `transport.*` codes are raised while services register
resources; management clients see them only through a start/restart failure,
whose code is then `service.start_failed` or the passed-through service code.

Per-endpoint error surface (besides `auth.*`, `request.*` and the `config.*`
codes of any write):

| Operation | Codes |
| --- | --- |
| `Discovered` | `service.scan_failed` |
| `ServiceDetail` | `service.name_required`, `service.not_found`, `service.scan_failed` |
| `StartService`, `RestartService` | `service.name_required`, `service.not_found`, `service.busy`, `service.canceled`, `service.start_failed`, `service.checksum_mismatch`, `service.unpacked_disabled`, `service.package_invalid`, `service.identity_mismatch`, `service.stop_failed` (restart), `service.scan_failed`, `service.closed` |
| `StopService` | `service.name_required`, `service.not_found`, `service.busy`, `service.canceled`, `service.stop_failed`, `service.closed` |
| `SetServiceDir`, `SetTempDir` | `request.missing_field`, `service.dir_invalid`; `SetServiceDir` may also return `service.scan_failed` after persisting |
| `PatchServiceConfig`, `PatchServiceParams` | `service.name_required`, `request.empty_patch`; an invalid value is `config.invalid` |

Session effects: `PutUser` and `DeleteUser` change the password hash or remove
the user, which invalidates that user's sessions inside `auth`
(fingerprint check); `admin` does no revocation itself. Deleting a user does
not cascade into `[Groups]` arrays. `SetTempDir` responses carry
`requires_restart` from `Services.TempDirRequiresRestart`.

Passed through: `config.*` (validation 400, file invalid 409, io 500, locked
503) from `conf`, `auth.hash_failed` from `auth`, and the `service.*` codes of
`internal/service/README.md`.
