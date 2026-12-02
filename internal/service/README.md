# internal/service

The service system hosts application packages (`.plg` archives or unpacked
directories) inside the kernel. A package is a *service* with one runtime
(`static`, `wasm` or `grpc`) that owns transports and binds HTTP and Socket.IO
routes to them. This package is the composition root and public facade; the
design is described here and in the subpackage READMEs. The user-facing
contracts (package format, routing, transports, volumes, params) live on the
docs site, e.g. [service routing](https://docs.arupa.dev/docs/arupa/v0/en/service/routing)
and [service package](https://docs.arupa.dev/docs/arupa/v0/en/service/package).

## Subpackages

| Package | Responsibility |
| --- | --- |
| `spec` | Backend-neutral contract: types, interfaces, `LaunchConfig`, `RestartPolicy`, error codes |
| `catalog` | Scans the service directory, validates `info.yaml`, publishes `service/catalog/<name>` to the `sys` KV namespace |
| `supervisor` | Per-service lifecycle state: start, stop, restart, retry/backoff, generation tokens |
| `runner` | Loads one package: prepare, launch (static, gRPC, WASM), register, rollback stack |
| `instance` | The runtime session of one running service, shared through narrow interfaces |
| `binding` | Owner-scoped transaction coordinator for transports and routes (`Controller`, `Scope`) |
| `route` | Route validation, conflict and reserved-path policy, matching, access checks, rewrite wrapping |
| `transport` | Prepared transports and their serving: static files, HTTP RPC, reverse proxy |
| `socketio` | Socket.IO namespaces and event dispatch |
| `httprewrite` | Prefix and `Location` rewriting shared by all HTTP transports |
| `host` | Host capabilities exposed to services: KV store, params, messages, file session |
| `files` | Host file API backend (confined volumes, cross-user helpers) |
| `registry` | Read model of running services, mirrored to `service/<instanceID>` in `sys` |
| `adapter/grpc`, `adapter/wasm` | Protobuf conversion between the wire contract and `spec` |

### Dependency directions

```text
service (root) ─► supervisor ─► runner ─► binding ─► route ─► transport
      │               │            │          │         │          │
      │               ├─► catalog  ├─► adapter/*
      │               └─► instance └─► host ─► files
      └─► registry, host, route, socketio (construction only; `socketio` is imported by the root only)
every package ─► spec ─► internal/access
```

Rules:

- Only the root package imports `internal/conf`. Everything else receives
  configuration as `spec` values or injected functions.
- `route` and `transport` never refer to each other's registries; only
  `binding` coordinates across them.
- `spec` imports nothing but `internal/access` and the standard library.
- Subpackages never import the root package.

### Ownership tree

```text
service.Manager
├── supervisor  discovery state and start/stop transitions
│   ├── catalog bundle scanning and info.yaml validation
│   └── runner  go-plugin, WASM/gRPC, inherited FD and manifest loading
├── host        KV, Params, messages and authenticated Host capabilities
├── binding     owner-scoped registration transaction coordinator
│   ├── route      validation, conflicts, matching, access and rewrite
│   ├── transport  static, RPC and reverse-proxy serving
│   └── socketio   namespaces and event dispatch
└── registry    published running-service read model
```

- The root converts host configuration into `spec` values
  (`spec.LaunchConfig`, `spec.RestartPolicy`, `spec.AccessPolicy`) and injects
  the rest as functions (error-page lookup, file-access lookup, directories).
- gRPC and WASM protobuf conversion is isolated under `adapter/grpc` and
  `adapter/wasm`. `instance.Instance` is the only shared runtime session:
  routing sees it through the narrow `spec.Endpoint` interface, while process
  handles stay captured by the runner's cleanup callback.
- `binding.Controller` is the only component that coordinates routes and
  transports; the two registries never refer to each other. It serializes
  cross-resource mutations, refuses to remove an in-use transport, publishes
  the service projection, and cleans up route-then-transport when the
  supervisor stops an owner.
- `route` decides whether and how a request reaches a binding, then calls the
  one uniform entry `transport.Binding.Serve`. The runner registers static
  manifests through the same `binding.Scope` that gRPC and WASM services use.
- A load has three phases: prepare (package checks, temp directory policy,
  checksum, params), launch (static manifest or gRPC/WASM backend) and
  register (bindings, host broker, `Register` handshake, identity check).
  Acquired resources are released by a reverse-order rollback stack
  (see [runner](runner/README.md)).
- Runtime registration: WASM and gRPC share one protobuf contract.
  `Service.Register` is only the identity handshake and supplies a go-plugin
  broker stream id; the service then calls `Host.RegisterTransport` and
  `Host.RegisterRoutes` (and the unregister operations). Closing a transport is
  explicit and immediate and is refused while a route references it. When a
  session ends, the kernel force-removes its routes and transports. A batch
  registration keeps successful items; any failed item marks the instance
  `degraded`.

## Facade

```go
type Options struct {
    Mux          *http.ServeMux  // receives the service HTTP fallback
    Socket       *netx.Socket    // global Socket.IO server
    Logger       *slog.Logger
    ReservedHTTP []string        // kernel-owned paths; a trailing "/" reserves the subtree
}

func NewManager(Options) (*Manager, error)

func (*Manager) Scan() error
func (*Manager) Entries() []ServiceEntry          // discovered services, sorted by name
func (*Manager) Running() []*spec.ServiceRecord   // running services, sorted by InstanceID
func (*Manager) Start(name string) error          // rescans, then starts
func (*Manager) Stop(name string) error
func (*Manager) Restart(name string) error        // rescans, stops, then starts
func (*Manager) LoadConfigured() error            // scan and start services with auto-start
func (*Manager) TempDirRequiresRestart() bool
func (*Manager) ServeHTTP(http.ResponseWriter, *http.Request)
func (*Manager) DispatchServiceMessage(context.Context, spec.ServiceMessage) (string, error)
func (*Manager) GetServiceParams(string) (map[string]string, error) // spec.ParamsStore
func (*Manager) PatchServiceParams(string, spec.ParamsPatch) error  // spec.ParamsStore
func (*Manager) Close() error
```

`ServiceEntry` embeds `supervisor.Snapshot` (package metadata, `Status`,
`RetryCount`, `NextRetryAt`, `LastExit`, `LastError`) and adds `Config
conf.Service`. `ServiceStatus` and `ExitResult` are re-exported.

## Published data

The read-only `sys` KV namespace is a public contract: `service/<instanceID>`
holds the JSON of `spec.ServiceRecord` (snake_case tags) and
`service/catalog/<name>` holds the JSON of `catalog.DiscoveredService` (Go
field names, no tags). Service types are `static`, `wasm` and `grpc`.

## Errors

Everything the management API surfaces is an `*errs.Error`. Messages are
lowercase and free of host paths; OS errors live in `Cause`.

| Code | Kind | HTTP | When |
| --- | --- | --- | --- |
| `service.name_required` | `KindInvalid` | 400 | empty service name (also `binding.Attach` with a missing owner state) |
| `service.not_found` | `KindNotFound` | 404 | unknown service, not in scan results, or (from `binding`) no active binding session for the owner |
| `service.busy` | `KindConflict` | 409 | state does not allow the operation; the message names the status |
| `service.canceled` | `KindConflict` | 409 | a manual stop cancelled this operation |
| `service.closed` | `KindUnavailable` | 503 | the manager is closed |
| `service.start_failed` | `KindFailed` | 502 | load, start, register or timeout failure |
| `service.checksum_mismatch` | `KindFailed` | 502 | package digest differs from the configured checksum |
| `service.unpacked_disabled` | `KindFailed` | 502 | directory package while `AllowUnpacked` is off |
| `service.package_invalid` | `KindFailed` | 502 | unreadable or malformed package, bad `info.yaml` |
| `service.identity_mismatch` | `KindFailed` | 502 | `Register` reply differs from `info.yaml` |
| `service.stop_failed` | `KindFailed` | 502 | unload or cleanup failure |
| `service.scan_failed` | `KindInternal` | 500 | service directory cannot be read |
| `service.invalid_owner` | `KindForbidden` | 403 | host API caller is not the owner it names |
| `service.params_invalid` | `KindInvalid` | 400 | params cannot be resolved |
| `route.invalid` | `KindInvalid` | 400 | route validation failed |
| `route.conflict` | `KindConflict` | 409 | ownership, method or static conflict, duplicate route id |
| `route.reserved` | `KindConflict` | 409 | pattern is, or lies under, a kernel-reserved path |
| `route.not_found` | `KindNotFound` | 404 | unregistering an unknown route |
| `transport.invalid` | `KindInvalid` | 400 | transport validation failed |
| `transport.conflict` | `KindConflict` | 409 | duplicate transport id |
| `transport.in_use` | `KindConflict` | 409 | transport is still referenced by a route |
| `transport.not_found` | `KindNotFound` | 404 | unregistering an unknown transport |

Registration results returned to services over the wire
(`spec.RegistrationResult`) carry the plain error text of these errors.
