# arupa/internal/service/registry

The read model of running services. It stores a copy of each running
service's `spec.ServiceRecord` and mirrors it as JSON into the read-only
`sys` KV namespace so services and the management API can discover each
other.

## Responsibilities

- Keep an in-memory map `instanceID -> *spec.ServiceRecord`.
- Publish `service/<instanceID>` to the `sys` namespace on `Add` and delete it
  on `Remove`.
- Return snapshots (`List`) and membership checks (`Has`).

## Not responsible for

- Deciding when a service is running (`supervisor`) or computing the record
  (`instance`, `binding`).
- Publishing `service/catalog/<name>` entries (`catalog`).
- Sorting; `List` returns records in map order. The root `Manager.Running`
  sorts by `InstanceID`.

## Key types and entry points

- `SystemStore`: `SystemSet(ns, key, value)` and `SystemDelete(ns, key)`
  (implemented by `host.Store`).
- `New(SystemStore) *Registry`.
- `Add(*spec.ServiceRecord)` (no-op for nil; clones, replaces an existing
  entry), `Remove(instanceID)`, `Has(instanceID)`, `List()`.

## Dependencies

Imports: `internal/service/host` (only for `host.SysNamespace`),
`internal/service/spec`.

Imported by: the root `internal/service` package. `supervisor` uses it through
its own small `Registry` interface (`Add`, `Remove`), so it does not import
this package.

## Behavior and invariants

- The published value is `json.Marshal` of `spec.ServiceRecord`; the JSON of
  `service/<instanceID>` is a public contract (see `spec`). A marshal failure
  is silently skipped, so the in-memory record can exist without a KV entry.
- Records are cloned on the way in and out, so callers cannot mutate registry
  state.
- A single `sync.RWMutex` guards the map. The KV write happens after the lock
  is released, so concurrent `Add` and `Remove` for one id could interleave KV
  updates; `supervisor` serializes the lifecycle operations of one service.
- The root package's binding publisher calls `Add` again after each
  registration change, but only when `Has(instanceID)` is true, so a service
  becomes visible only through the initial `binding.Controller.Publish` done
  by `supervisor` and is then kept current.

## Related

- [../spec/README.md](../spec/README.md), [../host/README.md](../host/README.md),
  [../binding/README.md](../binding/README.md), [../README.md](../README.md)
