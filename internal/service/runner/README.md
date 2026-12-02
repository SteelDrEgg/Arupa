# arupa/internal/service/runner

Loads exactly one service package into a running `instance.Instance`. It
knows how to prepare a package, launch a static manifest or a gRPC / WASM
backend, perform the `Register` handshake and roll everything back on failure.

## Responsibilities

- `prepare`: package stat, `AllowUnpacked` policy, re-read of `info.yaml`
  (the name must be unchanged), temp directory policy, SHA-256 checksum of the
  raw `.plg`, and params resolution (`spec.LaunchConfig.ResolveParams`).
- `launch`: static (extract archive or use the unpacked directory, read
  `manifest.yaml`, register through `binding.Scope`), or gRPC/WASM through
  `go-plugin` and wazero.
- `register`: attach bindings, set the file session content root, start the
  gRPC host broker, call `Register` and verify identity.
- Create the inherited Unix proxy listener for gRPC (`proxy.go`).
- Report WASM `proc_exit` as backend termination (`wasm_exit.go`).
- Own the reverse-order rollback stack (`rollback.go`).

## Not responsible for

- Lifecycle state, retries and publication (`supervisor`), or restart
  policy decisions.
- Route/transport rules (`route`, `transport`) and coordination (`binding`).
- Protobuf conversion (`adapter/*`) and file semantics (`files`).
- Reading host config; callers pass `spec.LaunchConfig`, a temp dir and
  injected funcs (`AllowUnpacked`, `FileAccess`).

## Key types and entry points

- `Options{API, Bindings, AllowUnpacked, FileAccess, RegisterTimeout}` and
  `New(Options) (*Loader, error)` (both `API` and `Bindings` are required).
- `(*Loader).LoadContext(ctx, catalog.DiscoveredService, spec.LaunchConfig,
  tempDir, access) (*LoadResult, error)`.
- `LoadResult{Loaded, RootPath, RunAsUser, TempDir}`.
- `Manifest{Version, Transports, Routes}` for static services (`version: 1`,
  unknown YAML fields rejected).

## Dependencies

Imports: `internal/errs`, `adapter/grpc`, `adapter/wasm`, `binding`,
`catalog`, `files`, `host`, `instance`, `spec`, the SDK protobuf packages,
`go-plugin`, wazero, grpc and `yaml.v3`.

Imported by: `supervisor` (as the `Loader` it calls) and the root package.

## Behavior and invariants

- Phases: prepare, then launch/register. Every acquired resource is pushed on
  a `rollbackStack` at acquisition and released newest-first. A *retaining*
  step (instance close) halts the unwind on failure so the resources it guards
  stay allocated; the non-nil `LoadResult.Loaded` is then returned alongside
  `service.stop_failed` and callers must finish cleanup before another load.
- Unwind order for runtime services: cancel and revoke, detach bindings (only
  if attached), close instance (backend unload with a 5 s timeout, file
  session, runtime dir), then the inherited listener and the file session.
- `Register` is bounded by `RegisterTimeout` (default 15 s; negative
  disables). The reply must match `info.yaml` `Name` and `Version`.
- Handshake: protocol version `spec.ContractVersion`, cookie
  `ARUPA_SERVICE=arupa-service-v2` (shared with service SDKs).
- Temp dir: required for archives and for unpacked gRPC (listener); unpacked
  static/WASM use their source directory and leave `TempDir` empty. The
  directory is created with `0755`.
- gRPC: the proxy socket `proxy.sock` (`0600`) lives in a `0700` runtime dir
  (`<tempDir>/runtime-*` for unpacked packages, otherwise `.runtime` beside
  the extracted package), is passed via `ExtraFiles` and in
  `RegisterRequest.Listeners` as id `proxy`, and the parent's copy is closed
  as soon as the backend load returns. Cleanup removes the runtime dir.
- Static: archive entries are extracted with `0700/0600` modes into
  `<tempDir>/plg-*`; absolute paths, `..`, symlinks and non-regular entries
  are rejected. `Content/` must exist. A manifest transport or route that
  fails to register marks the instance degraded but does not fail the load.
- Checksum applies to archives only (directories are rejected when a checksum
  is configured). Extraction and hashing honor context cancellation.
- The WASM Host is created with `adapterwasm.NewHostFunctions(api, name)`;
  gRPC uses `adaptergrpc.StartHostBroker` with the same `host.API` scoped by
  `WithResourceRegistrar(scope)` and `WithFiles(session)`.

## Proxy listener details

- One inherited listener belongs to the service session and can serve any
  number of proxy routes. Descriptor number and metadata reach the child in
  environment variables (`ARUPA_PROXY_FD`, `ARUPA_PROXY_LISTENER=proxy`,
  `ARUPA_PROXY_NETWORK=unix`, `ARUPA_PROXY_ADDRESS=<socket path>`; set in
  `proxy.go`) and in `RegisterRequest.Listeners`. Service authors normally see
  these only through the SDK. The kernel closes its duplicate after go-plugin
  has started the child and removes the runtime directory on unload.
- Process start, the main gRPC handshake and the reverse Host stream belong to
  `github.com/SteelDrEgg/go-plugin` and its `GRPCBroker`; the kernel opens no
  separate TCP callback server.
- Library limitations worked around here: `ClientConfigOverride` cannot return
  an error (the loader records preparation errors) and there is no
  post-`cmd.Start` hook, so the parent copies of inherited descriptors are
  closed as soon as the backend load returns. The broker exposes no per-stream
  stop handle; acceptable because it closes every Host stream when the client
  is unloaded.
- Archive extraction must not follow or create symlinks or special entries;
  static `source` paths must stay under `Content` (absolute and traversal
  rejected).

## Errors

- `service.start_failed` (`KindFailed`, 502): most load failures. Messages
  carry no host paths; causes are kept in `Cause`.
- `service.checksum_mismatch`, `service.unpacked_disabled`,
  `service.package_invalid` (from `catalog.ReadInfo`),
  `service.identity_mismatch` (all `KindFailed`, 502).
- `service.stop_failed` (`KindFailed`, 502): rollback failed after a load
  failure.
- Binding errors from `Attach` (for example `service.busy`) pass through.
- Context cancellation or deadline errors are returned unchanged; the
  supervisor classifies them.

## Related

- [../supervisor/README.md](../supervisor/README.md), [../binding/README.md](../binding/README.md),
  [../instance/README.md](../instance/README.md), [../catalog/README.md](../catalog/README.md),
  [../adapter/README.md](../adapter/README.md), [../files/README.md](../files/README.md)
- [../README.md](../README.md): package boundaries and load phases
