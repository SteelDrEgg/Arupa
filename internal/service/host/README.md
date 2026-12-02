# arupa/internal/service/host

Backend-neutral kernel capabilities exposed to services: the in-memory KV
store (including the read-only `sys` namespace) and `host.API`, the facade the
protocol adapters call after authenticating the caller.

## Responsibilities

- `Store`: namespaced in-memory KV with copy-on-read/write and a read-only
  `sys` namespace.
- `API`: KV access, Socket.IO emit, service-to-service messages, params
  get/patch, transport/route registration, logging and file operations.
- Reject unauthenticated calls: operations that take a `source` fail when it
  is empty. The source is fixed by the kernel per session, never supplied by
  the service.

## Not responsible for

- Wire protocols or protobuf (`adapter/grpc`, `adapter/wasm`).
- Implementing messaging, params or registration; `API` delegates to
  injected `spec.MessageDispatcher`, `spec.ParamsStore` and
  `spec.ResourceRegistrar`.
- File logic (`files`); `API` only forwards to a `files.Session`.

## Key types and entry points

- `SysNamespace = "sys"`.
- `Store`: `NewStore`, `Get`, `Set`, `Delete`, `List(ns)` (empty `ns` lists
  namespaces; results sorted), plus kernel-only `SystemSet` and
  `SystemDelete` that bypass the read-only flag.
- `KV` interface (`Get`, `Set`, `Delete`, `List`) that `Store` satisfies.
- `NewAPI(kv, emitter, log)`, `SetMessageDispatcher`, `SetParamsStore`,
  `SetResourceRegistrar`.
- Session clones: `WithResourceRegistrar(r)` (the per-service
  `binding.Scope`) and `WithFiles(session)`.
- Capability methods: `KVGet/KVSet/KVDelete/KVList`, `Emit`, `ServiceMessage`,
  `GetParams`, `PatchParams`, `RegisterTransport`, `UnregisterTransport`,
  `RegisterRoutes`, `UnregisterRoutes`, `Log`, `Files`.

## Dependencies

Imports: `internal/service/files`, `internal/service/spec`.

Imported by: `adapter/grpc`, `adapter/wasm`, `catalog` and `registry` (for
`SysNamespace`), `runner`, and the root package.

## Behavior and invariants

- `sys` is read-only to services: `Set` and `Delete` on it return an error.
  Only the kernel (`registry`, `catalog`) writes it through `SystemSet` and
  `SystemDelete`. Keys written there are a public contract:
  `service/<instanceID>` (`spec.ServiceRecord`) and
  `service/catalog/<name>` (`catalog.DiscoveredService`).
- `Store` copies values on read and write; one `RWMutex` guards all
  namespaces. There is no persistence.
- `API` is shared configuration; per-session state is applied with
  `WithResourceRegistrar` / `WithFiles`, which return shallow clones so
  sessions never share a file session or registrar.
- `ServiceMessage` overwrites `Source` with the authenticated caller and
  requires a non-empty `Target`. The same `source` check guards params and
  registration calls.
- Without a configured registrar, `RegisterRoutes` returns a degraded
  `RegistrationResult` with an error; `Files` returns a `files.Closed` error
  reply when no session is installed.
- `Log` maps `debug`, `warn`/`warning`, `error` and defaults to info, adding
  `component=service` and `from=<source>`.

## Errors

`API` returns plain `error` values (`fmt.Errorf`) for missing configuration
or unauthenticated sources, and relays whatever the injected delegates
return (for example `route.*` / `transport.*` `*errs.Error` values from the
`binding.Scope`, `service.*` from the params store).

## Related

- [../files/README.md](../files/README.md), [../adapter/README.md](../adapter/README.md),
  [../binding/README.md](../binding/README.md), [../registry/README.md](../registry/README.md),
  [../catalog/README.md](../catalog/README.md)
- [../README.md](../README.md): service package map
