# arupa/internal/service/supervisor

Owns discovery state and the lifecycle of every service: scan results, start,
stop, restart, exit watching, retry with backoff and shutdown. It decides
*when* a service runs; `runner` decides *how* it is loaded.

## Responsibilities

- `Scan`: run `catalog.Discover`, keep one entry per name, publish and
  unpublish catalog entries.
- `Start`, `Stop`, `Restart`, `StartConfigured`, `LoadConfigured`, `Close`.
- Track status per service: `discovered`, `starting`, `running`, `degraded`,
  `stopping`, `failed`, `backoff`, `exited`.
- Watch for backend exit (no polling) and apply the restart policy with
  jittered exponential backoff.
- Publish the running record to the registry after a successful load, and
  detach bindings and remove the record on cleanup.
- Route `DispatchServiceMessage` to the target instance's connection.

## Not responsible for

- Loading packages or process handles (`runner`), binding resources
  (`binding`), or building configuration (the root package injects it as
  funcs: `LaunchConfig`, `RestartPolicy`, `ServiceAccess`, ...).
- Parsing restart policy strings (`spec.RestartPolicy` comes from the root).

## Key types and entry points

- `New(Options) *Supervisor`. `Options` injects `ServiceDir`, `AllowUnpacked`,
  `LaunchConfig`, `RestartPolicy`, `ServiceAccess`, `ConfiguredServiceNames`,
  `Catalog`, `Loader`, `Bindings`, `Registry`, `Logger` and timing overrides
  (`StartTimeout`, `StopTimeout`, `BackoffMin/Max`, `StablePeriod`,
  `RetryDelay`).
- `Loader` and `Registry` interfaces (the runner and the registry satisfy
  them; tests inject fakes).
- `Snapshot` (embeds `catalog.DiscoveredService` plus `Status`, `RetryCount`,
  `NextRetryAt`, `LastExit`, `LastError`) and `ServiceStatus`.
- `Scan`, `Entries` (sorted by name, discovered only), `Start`, `Stop`,
  `Restart`, `StartConfigured`, `LoadConfigured`, `TempDirRequiresRestart`,
  `DispatchServiceMessage`, `Close`.

## Dependencies

Imports: `internal/errs`, `binding`, `catalog`, `instance`, `runner`, `spec`.

Imported by: the root `internal/service` package only.

## Behavior and invariants

- Two lock levels per service: `serviceEntry.opMu` serializes load,
  publication, detach and backend cleanup; the supervisor `mu` protects state.
  Cancellation must never wait for `opMu`.
- Each manual `Start`/`Restart` creates a new cycle context, bumps the
  `generation` token, sets `wanted`, and resets the retry budget. Every
  asynchronous completion (load result, exit watcher, retry timer) re-checks
  `wanted`, the generation and the cycle before mutating state, so stale
  results cannot affect a replacement session.
- Start timeout 30 s, stop (cleanup) timeout 5 s, stable period 30 s.
  Backoff doubles from 1 s up to 30 s with up to 20% downward jitter. A
  service that has been running for the stable period resets its retry count
  when it next exits. `AllowsRetry` is checked both when scheduling and when
  the timer fires.
- Status `degraded` is derived from `Instance.Degraded()` while running.
  `Start` is allowed only from `discovered`, `failed` or `exited` with no
  loaded instance.
- Failed cleanup retains the instance, marks the entry `failed`, sets
  `wanted=false` and blocks a new start (`service.busy`) until `Stop` or
  `Close` retries cleanup.
- Cleanup order (`cleanupLoaded`): `Cancel`, `Revoke`, `Bindings.Detach`,
  `Registry.Remove`, then `Instance.CloseContext`.
- Publication happens while holding `mu` via `Bindings.Publish(name,
  registry.Add)`, so a concurrent `Stop` cannot remove a record that a
  completing start then re-publishes.
- `Scan` preserves entries and operation locks for running services whose
  package disappeared; entries in `backoff` whose package vanished become
  `failed`/`exited`. Missing configured services are only logged.
- Manual stop intent and retry counters are in memory only.
- `Close` sets `closing`, cancels cycles and timers, waits for workers, then
  stops every entry, joining cleanup errors.

## Restart policy internals

| Restart | Boot start | Exit code 0 | Abnormal exit or start failure |
| --- | --- | --- | --- |
| `no` | no | stay stopped | stay failed |
| `always` | yes | restart | retry without limit |
| `on-failure` | yes | stay stopped | retry without limit |
| `on-failure:N` | yes | stay stopped | retry at most N consecutive times |

- The initial start does not consume a retry (`on-failure:3` allows four
  attempts in one failure sequence; `on-failure:0` starts on boot but never
  retries). There is no separate AutoStart setting; `Restart` decides both.
- Backoff is about 1, 2, 4, 8, 16, then 30 s with up to 20% downward jitter. A
  manual `Start` or `Restart` resets the budget.
- Exit classification: gRPC termination comes from go-plugin's process-wait
  notification (no PID polling, no health probes); exit code 0 is normal,
  nonzero or signal termination is a failure. WASM `proc_exit` is reported
  including code 0. Application/RPC errors, HTTP failures, registration
  degradation and a live but unresponsive process never trigger a restart.
  Static services have no exit events, but a failed static load follows the
  same retry policy.
- A policy change does not start or stop a running service; the current policy
  is read when scheduling a retry and again when its timer fires. Each launch
  re-reads configuration and package metadata, so a retry can load an updated
  package at the same path.
- Manual `Stop` cancels startup and pending retries and keeps the service
  stopped even under `always`; `Restart` also works from stopped or failed.
  Close order and cleanup failure rules are under Behavior above. Old exit
  notifications and Host resource callbacks cannot mutate a replacement
  session (generation checks).

## Errors

`errors.go` classifies results (`classifyStart` keeps existing classification,
maps cancellation to `service.canceled`, deadline to `service.start_failed`):

- `service.name_required` (400), `service.not_found` (404), `service.busy`
  (409), `service.canceled` (409), `service.closed` (503),
  `service.start_failed` (502, including invalid restart policy or launch
  configuration), `service.stop_failed` (502).
- Codes produced by the runner (`service.checksum_mismatch`, ...) pass
  through unchanged. `DispatchServiceMessage` to an unknown target returns a
  plain error.

## Related

- [../runner/README.md](../runner/README.md), [../binding/README.md](../binding/README.md),
  [../catalog/README.md](../catalog/README.md), [../instance/README.md](../instance/README.md),
  [../registry/README.md](../registry/README.md), [../README.md](../README.md)
- User-facing restart semantics:
  [service configuration](https://docs.arupa.dev/docs/arupa/v0/en/kernel/config-services)
