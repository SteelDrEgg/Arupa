# internal/conf

`conf` owns the kernel's configuration: it loads and validates `config.toml`,
holds the single effective in-memory configuration, answers typed queries
about it, and applies validated, atomic, layout-preserving updates back to the
file. Every other package reads configuration through `conf` functions and
keeps no second long-lived copy. The user-facing file format and its
operational meaning are documented on the docs site:
[kernel configuration](https://docs.arupa.dev/docs/arupa/v0/en/kernel/config-kernel).
This page covers the implementation.

## Responsibilities

- `LoadConfig(path)`: select the config file and load it. A missing file is
  created empty (mode `0600`); hard-coded defaults stay implicit (listen
  `:8080`, log `json`/`info`, `ServiceDir` `services`, `ServiceTempDir` `tmp`).
- `Reload()`: re-read the whole file and publish it only if the whole file is
  valid.
- `Update(ops...)`: a serialized read-modify-write transaction over JSON
  Pointer operations (`Set`, `Remove`, `JoinPath`).
- Validation (`validate.go`, `pages.go`, `volumes.go`, `services.go`): unknown
  or wrongly cased keys, `Listen` form (`host:port` / `:port`, numeric or
  named port; no DNS lookup and no bind probe), `SessionTTL`, log
  format/level, route patterns, page status and path, volumes, service
  restart policy and checksum. All problems are collected into one aggregate
  error.
- Read accessors returning copies: `GetListen`, `GetTLS`, `GetLog`,
  `GetSessionTTL`, `APIEnabled`, `GetUserPasswordHash`, `GetGroupsForUser`,
  `GetUsersWithGroups`, `GetUserWithGroups`, `GetGroups`, `GetRouteAllow`,
  `GetPages`, `GetPagePath`, `GetAllowUnpacked`, `GetServicePaths`,
  `GetServices`, `GetServiceSettings`, `GetServiceAllows`, `GetServiceNames`,
  `GetFileAccess`.
- Persistence: atomic file replacement and cross-process locking.

## Not responsible for

- Interpreting what a service name or policy means (the service manager does;
  `conf` treats `Services.default` like any other name).
- Hashing passwords or sessions: [internal/auth](../auth/README.md).
- Deciding which API fields need a restart: [internal/admin](../admin/README.md).
- Creating the log output: [internal/logx](../logx/README.md).

## Key types and entry points

- `Config` (`types.go`): `Listen`, `SessionTTL` (string), `TLS`, `Log`, `API`,
  embedded `Auth` (`Users` name to bcrypt hash, `Groups` name to users),
  `Route.Allow`, embedded `ServiceSystem` (`ServiceDir`, `AllowUnpacked`,
  `ServiceTempDir`, `Services`), `Pages`, `Volumes`.
- `Service`: `Restart`, `RunAsUser`, `Checksum`, `Allow`, `Volumes`, `Params`;
  methods `SHA256Checksum`, `AutoStart`.
- `ParseRestartPolicy` and `RestartPolicy{Mode, MaxRetries}`
  (`no`, `always`, `on-failure[:n]`, plus legacy boolean aliases).
- `APICapability` constants (`User`, `Group`, `Pages`, `Access`, `Service`,
  `Log`, `Network`) for `APIEnabled`; `ConfigField`, `LogField`, `RouteField`,
  `ServiceField` name the pointer segments.
- `ValidatePage`, `ValidatePageStatus`, `ValidatePagePath`.
- `Operation`, `Set`, `Remove`, `JoinPath`, `Update`.

## Dependencies

Imports `internal/errs` and `internal/netx` (route-pattern validation), the
standard library, `BurntSushi/toml` (decode), `pelletier/go-toml/v2/unstable/edit`
(layout-preserving edits) and `golang.org/x/sys/unix`. Imported by `cmd`,
`logx`, `auth`, `admin`, `web` and `service` (root only).

## Behavior and invariants

- The kernel refuses to start on an invalid `config.toml` (`cmd` prints every
  problem to stderr and exits 2). `Reload` and `Update` never publish an
  invalid configuration; the previous one stays effective.
- Validation collects every problem. A TOML syntax error is returned alone
  with file, line and column.
- Writes are atomic: temp file in the same directory, `chmod 0600`, fsync,
  rename, then a directory fsync (`syncdir_*.go`).
- `Update` takes an exclusive advisory lock on `<config>.lock` (`flock` on
  Unix, `LockFileEx` on Windows, no-op elsewhere), polled every 50 ms for up
  to 10 s, plus the in-process mutex, for the whole transaction. Readers and
  `Reload` do not lock because the file is replaced atomically. Editors that
  write in place bypass the lock.
- `Update` re-reads and validates the latest file first, edits a copy and a
  TOML document in parallel, checks both agree, writes the file, then
  publishes in memory. Comments and ordering outside the edited value are
  preserved. `Remove` of a missing path succeeds; `Set` rejects nil; arrays
  are replaced whole.
- `SessionTTL` is a Go duration string. Unset means 24h; `0` or `0s` means
  sessions never expire; negative or unparsable is invalid. `GetSessionTTL`
  falls back to 24h on a parse error.
- `Pages` keys must be canonical decimal HTTP statuses (100-599); values must
  be local absolute paths (`/x`, not `//x`).
- `Route.Allow` keys are `/path` or `METHOD:/path`; a trailing `/` selects a
  subtree and `/*` is rejected.
- Accessors return copies, so callers cannot mutate the live configuration.
- Group membership by user is derived from `Groups` and need not match `Users`.

## Reload and update internals

- `Reload` decodes the whole file strictly (unknown or miscased keys are
  rejected), validates the candidate, and swaps it in only if valid. An empty
  file is valid and selects the hard-coded defaults.
- `Update` is a transaction under the in-process mutex and the file lock:
  read and validate the latest file, apply the operations to a shallow
  copy-on-write candidate and to a layout-preserving TOML document, verify both
  results are equivalent, atomically replace the file, then publish the
  candidate. A validation or persistence failure leaves the in-memory
  configuration unchanged. Because it starts from disk, a successful `Update`
  also makes other valid external edits effective; an invalid disk document
  fails with `config.file_invalid`.
- Operation paths are case-sensitive JSON Pointers. Fixed names come from the
  `ConfigField`, `LogField`, `RouteField` and `ServiceField` constants; dynamic
  map keys are escaped with `JoinPath`. Operations in one `Update` apply in
  order; missing map nodes are created by `Set`.
- Only the bytes of an updated path are rewritten. Replacing or removing a
  whole table also removes the comments attached to it.
- All reloads and updates are serialized by `conf`; readers take a read lock
  and receive copies.

## Semantics other packages rely on

- API capabilities: `APIEnabled(capability)` is evaluated per request, so a
  reload needs no mux rebuild. Missing `[API]` fields are false.
- `Route.Allow` matching (`netx/path.go`, applied by `auth.RouteAccess`):
  path-only keys match every method, `METHOD:/path` keys are method-qualified
  (uppercase; `GET` also covers `HEAD`); the longest path wins, and at the same
  path an exact method rule beats GET's HEAD compatibility, which beats a
  path-only rule; an absent rule and an empty group list both allow.
- Service entries: `Services.default` is an ordinary entry to `conf`; the
  service root package overlays `Services.<name>` on it
  (`internal/service/config.go`). Unset `Allow` inherits, explicit `Allow = []`
  replaces with an empty list (public). Unset `Volumes` inherits, `Volumes = []`
  grants none (the implicit Content volume stays). Blank `RunAsUser` and
  `Checksum` do not override inherited values; `Params` merge by key.
- Volumes: values are host paths (directory or single file, relative to the
  working directory). Empty names or paths, empty service volume names and
  references to undefined volumes are validation errors; the empty alias is the
  Content copy and is never configured. Published atomically with the rest of
  the configuration.
- Sessions are checked in `auth` against live configuration: older than
  `SessionTTL` (so a reload changes the lifetime of existing sessions), user
  removed, or password-hash fingerprint changed. Group changes need no
  revocation because groups are resolved per request. The cookie lifetime is
  `SessionTTL`, or 400 days when it is 0.
- Effect boundaries: `Listen`, `TLS` and `Log` are read once at startup
  (`cmd`); `admin` reports `requires_restart` by comparing against the values
  applied at start. `ServiceTempDir` is compared with the directory each
  running service was loaded with (`Services.TempDirRequiresRestart`);
  unpacked static and WASM services do not use it. Everything else is read per
  request or per scan/load/open: `Users`, `Groups`, `Route`, `Pages`, service
  `Allow` (even for running services), `ServiceDir`/`AllowUnpacked` (next scan
  or load; disabling does not stop running services), service `Restart`
  (checked at boot and each retry decision, and again when a retry timer
  fires), `Volumes` and file-access `RunAsUser` (next open or path operation;
  open handles keep their identity), gRPC `RunAsUser` and `Checksum` (next
  start), `Params` (next query or start).
- `AllowUnpacked`: unpacked services use their source directory directly and
  are never copied to `ServiceTempDir`; a checksum (also inherited) fails the
  directory load. gRPC services still use `ServiceTempDir` for the proxy
  listener.
- Restart policies: `no`, `always`, `on-failure[:N]`; `ParseRestartPolicy`
  also accepts the legacy boolean aliases (`yes/true/on/enable/enabled/1` map
  to `always`, `false/off/disable/disabled/0` to `no`) and rejects negative or
  out-of-range limits. Retry behavior is in
  [internal/service/supervisor](../service/supervisor/README.md).

## Errors

All errors are `*errs.Error`. Problems inside a document are `Details`, each
with a `Field` (TOML dotted path).

| Code | Kind | HTTP | CLI exit | Meaning |
| --- | --- | --- | --- | --- |
| `config.syntax` | invalid | 400 | 2 | TOML syntax error with position |
| `config.invalid` | invalid | 400 | 2 | aggregate; details hold the problems |
| `config.unknown_field` | invalid | 400 | 2 | unknown or miscased key (detail) |
| `config.invalid_value` | invalid | 400 | 2 | value failed validation, nil `Set`, wrong type |
| `config.invalid_path` | invalid | 400 | 2 | malformed pointer or unknown path |
| `config.file_invalid` | conflict | 409 | 1 | file on disk (edited externally) is invalid during `Update` |
| `config.io` | internal | 500 | 1 | read, write, create or lock failure; path-free message, OS error in `Cause` |
| `config.locked` | unavailable | 503 | 1 | lock not acquired within 10 s |

## Related

- User-facing configuration reference: [kernel configuration](https://docs.arupa.dev/docs/arupa/v0/en/kernel/config-kernel), [API errors](https://docs.arupa.dev/docs/arupa/v0/en/kernel/api-errors)
- [internal/errs](../errs/README.md), [internal/netx](../netx/README.md), [internal/admin](../admin/README.md), [internal/auth](../auth/README.md)
