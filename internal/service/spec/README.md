# arupa/internal/service/spec

The backend-neutral contract of the service system: the types, interfaces,
launch/restart configuration and stable error codes that every other service
subpackage depends on. It contains no loader, routing, lifecycle or protobuf
logic, so it can be imported everywhere without creating cycles.

## Responsibilities

- Declare service, transport and route shapes (`ServiceType`, `Transport`,
  `Route`, `HTTPRoute`, `SocketIORoute`, `ProxyTarget`, `RewriteRule`) with
  `json` and `yaml` tags. The same types are decoded from `manifest.yaml`.
- Declare the runtime-neutral wire values passed between kernel and service
  (`RegisterRequest`, `HTTPRequest`, `SocketEvent`, `EmitInstruction`,
  `ServiceMessage`, `RegistrationResult`, ...).
- Define the narrow interfaces that decouple packages (`Conn`, `Endpoint`,
  `BindingOwner`, `Emitter`, `MessageDispatcher`, `ParamsStore`,
  `ResourceRegistrar`).
- Parse launch policy: `LaunchConfig.ResolveParams` and `RestartPolicy`.
- Own the stable error code constants (`codes.go`).
- Provide `CloneServiceRecord` for safe publication and concurrent reads.

## Not responsible for

- Any I/O, process handling, routing decisions or protobuf conversion.
- Reading host configuration (`internal/conf`); the root package converts it
  into `LaunchConfig` and `RestartPolicy`.
- Constructing `*errs.Error` values; packages do that using these codes.

## Key types and entry points

- `ContractVersion = 2`: the only `info.yaml` `ContractVersion` accepted.
- `ServiceType` (`static`, `wasm`, `grpc`), `TransportType` (`static`, `http`,
  `socket.io`, `proxy`), `ProxyNetwork` (`inherited`, `unix`, `tcp`).
- `ServiceRecord`: the public projection of a running service (JSON tags
  `instance_id`, `name`, `version`, `type`, `path`, `transports`, `routes`).
- `ExitResult` / `ExitResult.Failed()`: exit code `-1` means a signal or an
  unknown code; `Failed()` is true for a nonzero code or a non-empty error.
- `Conn`: `Register`, `HandleHTTP`, `HandleSocketEvent`, `HandleServiceMessage`.
- `Endpoint`: `Connection`, `AccessPolicy`, `CallContext`, `EventContext`.
  `BindingOwner` adds `AddTransport`, `RemoveTransport`, `AddRoute`,
  `RemoveRoute`, `MarkDegraded`, `SnapshotRecord`.
- `RestartPolicy{Mode, MaxRetries}` with `AutoStart()` and
  `AllowsRetry(failed, retries)`. `MaxRetries == -1` is unlimited.
- `LaunchConfig{RunAsUser, ChecksumSHA256, Params}` and
  `ResolveParams(lookup)`.
- `CloneServiceRecord(*ServiceRecord) *ServiceRecord`.
- `User` and `AccessPolicy` are aliases of the `internal/access` types.

## Dependencies

Imports: only `internal/access` and the standard library.

Imported by: `adapter/grpc`, `adapter/wasm`, `binding`, `catalog`, `host`,
`httprewrite`, `instance`, `registry`, `route`, `runner`, `socketio`,
`supervisor`, `transport`, the root `internal/service` package, and
`internal/admin`. It must never import another `internal/service/*` package.

## Behavior and invariants

- `ServiceRecord` JSON is a public contract: it is published as
  `service/<instanceID>` in the read-only `sys` KV namespace. Do not rename
  or retag its fields (nor those of `Transport` and `Route`, which are
  embedded) without treating it as a breaking change.
- `AllowsRetry`: retry only for `always`, or `on-failure` with a failed exit,
  and while `MaxRetries < 0 || retries < MaxRetries`. The initial start is not
  a retry.
- `ResolveParams`: plain values pass through; `env://NAME` is required
  (unset is an error); `env://NAME?` is optional (unset becomes `""`). An empty
  name or a name with surrounding whitespace is an error. The lookup function
  is injected and must not be nil.
- `CloneServiceRecord` copies `Transports`, `Routes`, proxy targets, rewrite
  rules, event lists and access groups so published records never alias
  mutable state. It always returns non-nil slices for transports and routes.
- `ParamsPatch` carries `Set` and `Delete`; interpretation lives in the root
  package.

## Errors

`codes.go` defines the codes only (see
[../README.md](../README.md#errors) for Kind and HTTP status of each):
`service.*` (name_required, not_found, busy, closed, canceled, start_failed,
stop_failed, scan_failed, checksum_mismatch, unpacked_disabled,
package_invalid, identity_mismatch, invalid_owner, params_invalid),
`route.*` (invalid, conflict, reserved, not_found) and `transport.*`
(invalid, conflict, in_use, not_found).

## Related

- [../README.md](../README.md), [../instance/README.md](../instance/README.md),
  [../binding/README.md](../binding/README.md)
- [../README.md](../README.md): service package map
