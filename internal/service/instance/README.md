# arupa/internal/service/instance

`instance.Instance` is the backend-neutral runtime session of one running
service. It holds the connection to the service, the mutable public
`spec.ServiceRecord`, the lifecycle context and the cleanup callbacks. Other
packages see it only through `spec.Endpoint` and `spec.BindingOwner`.

## Responsibilities

- Expose the data-plane view (`Connection`, `AccessPolicy`, `CallContext`,
  `EventContext`) used by `transport` and `socketio`.
- Hold and mutate the service record under a mutex (`AddTransport`,
  `RemoveTransport`, `AddRoute`, `RemoveRoute`, `UpdateIdentity`) and hand out
  deep copies via `SnapshotRecord`.
- Track the degraded flag (`MarkDegraded`, `Degraded`).
- Own ordered, idempotent teardown (`Cancel`, `Revoke`, `Close`, `CloseContext`).
- Surface backend termination (`Done`, `ExitResult`).

## Not responsible for

- Starting processes or WASM modules; `runner` builds an `Instance` from
  `Options` and captures process handles inside the `CloseBackend*` callbacks.
- Deciding when to retry, restart or publish; that belongs to `supervisor`.
- Registering routes or transports (`binding`).

## Key types and entry points

- `Options`: `Connection`, `Record`, `Access`, `CloseBackend` /
  `CloseBackendContext`, `Done`, `ExitResult`, `RevokeFiles`,
  `CloseFilesContext`, `StopHostBroker`, `CleanupDirs`.
- `New(Options) *Instance` (clones `Record` and `CleanupDirs`).
- `Connection`, `AccessPolicy` (returns a copy of the current policy from the
  injected func, so it reflects live configuration), `CallContext(parent)`,
  `EventContext()`.
- `SnapshotRecord`, `InstanceID`, `UpdateIdentity(name, version)`.
- `Cancel`, `Revoke`, `Close`, `CloseContext(ctx)`.
- `Done() <-chan struct{}`, `ExitResult() (spec.ExitResult, bool)`.

All methods are nil-receiver safe.

## Dependencies

Imports: `internal/service/spec`.

Imported by: `runner` (constructs it), `supervisor` (holds and closes it).

## Behavior and invariants

- Contexts: `CallContext` merges the caller context with the instance
  lifecycle context, so `Cancel` aborts in-flight calls. When the lifecycle is
  already cancelled the returned context is cancelled immediately.
  `EventContext` is `CallContext(context.Background())`.
- Record access is guarded by `recordMu`; callers must use `SnapshotRecord`
  rather than reading the record directly. The degraded flag is an atomic
  bool.
- Teardown order in `CloseContext`: `Cancel` (lifecycle), `Revoke`
  (revokes file session, then stops the host broker; runs once), backend close
  (`CloseBackendContext`, else `CloseBackend`), file session close, then
  removal of `CleanupDirs`.
- `CloseContext` is serialized by a one-slot gate, honors the context while
  waiting for the gate and between steps, and is safe to retry: a failed
  backend close is retried, a successful one is not repeated, and a failed step
  leaves later resources (files, directories) allocated. After success further
  calls return nil.
- `Revoke` is meant to run before bindings are detached so late Host callbacks
  stop first; `supervisor.cleanupLoaded` calls `Cancel`, `Revoke`, detaches,
  then closes.

## Related

- [../spec/README.md](../spec/README.md), [../runner/README.md](../runner/README.md),
  [../supervisor/README.md](../supervisor/README.md),
  [../binding/README.md](../binding/README.md)
- [../README.md](../README.md): service package map
