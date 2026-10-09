# Service architecture v2

The kernel treats a `.plg` package, or an unpacked directory when
`AllowUnpacked = true`, as a **service**. A service has one runtime
(`static`, `wasm`, or `grpc`), owns zero or more transports, and binds routes to
those transports. Identity/lifecycle, transport registration, and routing are
separate layers.

## Package files

`info.yaml` contains the stable identity and runtime metadata:

```yaml
Name: docs
Version: 1.0.0
Type: static
ContractVersion: 2
```

`grpc` and `wasm` services also declare `Command`. A static service declares
its resources in `manifest.yaml`:

```yaml
version: 1
transports:
  - id: assets
    type: static
    source: public
routes:
  - id: site
    transport: assets
    http:
      pattern: /
```

Static sources are relative to the package's `Content` directory. Absolute
source paths and traversal are rejected. Archive extraction also rejects
symlinks and special entries.

## Runtime registration

WASM and gRPC use the same protobuf contract. `Service.Register` performs only
the identity handshake and supplies a `go-plugin` broker stream ID; the service
dials that stream and calls `Host.RegisterTransport`,
`Host.RegisterRoutes`, and their matching unregister operations to manage
resources. Static manifests go through those same kernel registries.

Available transports:

- `static`: serve a file or directory from package content.
- `http`: serialize one HTTP request/response through the service RPC.
- `socket.io`: forward declared Socket.IO events through the service RPC.
- `proxy`: stream HTTP, WebSocket, or an upstream-owned Socket.IO connection to
  an inherited, Unix, or TCP HTTP listener.

Closing a transport is explicit and immediate. A transport cannot be
unregistered while a route still references it. When a service session exits,
the kernel forcibly removes all of its routes and transports so dead bindings
cannot remain.

## Lifecycle and restart policy

`Services.<name>.Restart` selects both host startup behavior and the action
after a service exits. There is no separate AutoStart configuration field.

| Restart | Start on host boot | Exit code 0 | Abnormal exit or startup failure |
| --- | --- | --- | --- |
| `no` | No | Stay stopped | Stay failed |
| `always` | Yes | Restart | Retry without a limit |
| `on-failure` | Yes | Stay stopped | Retry without a limit |
| `on-failure:N` | Yes | Stay stopped | Retry at most N consecutive times |

The initial start does not consume a retry. `on-failure:3` therefore permits
four attempts in a continuous failure sequence; `on-failure:0` starts on boot
but does not retry. A service that has registered successfully and run for at
least 30 seconds resets its consecutive retry budget when it next exits.
Retry delays grow approximately 1, 2, 4, 8, 16, then 30 seconds, with up to
20% downward jitter. A manual Start or Restart resets the budget.

Empty Restart defaults to `no` unless inherited from `Services.default`.
Legacy true aliases (`yes`, `true`, `on`, `enable`, `enabled`, `1`) map to
`always`; false aliases (`false`, `off`, `disable`, `disabled`, `0`) map to
`no`. Invalid policies, negative limits, and limits outside the platform's
integer range are rejected during configuration loading and updates.

gRPC termination is observed through go-plugin's existing process-wait
notification. The kernel does not poll PIDs or issue health probes. Exit code
0 is normal; nonzero exits and signal termination are failures. WASM
`proc_exit` is also reported, including exit code 0. Application/RPC errors,
HTTP failures, resource-registration degradation, and a live unresponsive
process do not trigger restart. Static services have no process-exit events,
but failed static loads follow the same retry policy.

Startup has a 30-second context budget, including a 15-second Register limit.
Backend cleanup has a 5-second budget. Cleanup failure retains the instance
and runtime directories, marks the service failed, and blocks replacement
until Stop or Close successfully retries cleanup.

Manual Stop cancels startup and pending retries and keeps the service stopped
even under `always`. Manual Restart serializes cleanup and a fresh start and
also works for stopped or failed services. These manual-stop intentions and
retry counters are in memory; a new host process applies the boot rules above.
Close rejects new launches, cancels startup, exit watchers and retry timers,
waits for active operations, and reports cleanup errors. Old notifications and
Host resource callbacks cannot mutate a replacement session.

Management responses expose `backoff` and `exited` states alongside the
existing states, plus `retry_count`, `next_retry_at`, `last_exit`, and
`last_error`. The current effective policy is checked when deciding to retry
and again when its timer fires. A policy change does not proactively start or
stop an existing service. Each launch reads current configuration and package
metadata; automatic retries can load an updated package at the same path.

## gRPC proxy listener

Before a gRPC child starts, the kernel creates:

```text
tmp/plg-xxxxxx/.runtime/       0700
tmp/plg-xxxxxx/.runtime/proxy.sock  0600
```

The listening socket is inherited through `exec.Cmd.ExtraFiles`. Its descriptor
number and metadata are supplied in both environment variables and
`RegisterRequest.listeners`. One listener belongs to the service session and
may serve any number of proxy routes. The kernel closes its duplicate after
`go-plugin` has started the child and removes the runtime directory on unload.

Process startup, the main gRPC handshake, and the reverse Host API stream remain
owned by `github.com/SteelDrEgg/go-plugin` and its `GRPCBroker`; the kernel does
not create a separate TCP callback server.

The current library hook is sufficient but has limitations worth improving
upstream: `ClientConfigOverride` cannot return an error, and it has no
post-`cmd.Start` callback for promptly closing parent copies of inherited
descriptors. The kernel therefore records preparation errors and closes its
copies when `Manager.Load` returns. The wrapper's `GRPCBroker` also does not
expose a per-stream stop handle; today this is acceptable because the broker
closes every Host stream when the service client is unloaded.

## HTTP routing

- A path cannot be shared by different owners, even for different methods.
- An empty method means wildcard and conflicts with every method.
- Static and non-static routes conflict at the same path.
- Exact and prefix routes coexist; the longest matching pattern wins.
- A batch keeps successful registrations. Any failed item marks the service
  `degraded`.

Proxy requests retain end-to-end request headers, including `Cookie` and
`Authorization`. Go's reverse proxy manages hop-by-hop headers and writes
verified forwarding metadata. The kernel always removes caller-supplied
identity headers and injects:

- `X-Arupa-Authenticated`
- `X-Arupa-User`
- one `X-Arupa-Group` value per verified group

HTTP RPC, static, and proxy routes preserve the matched route prefix by
default. Routes can explicitly remove it before transport dispatch:

```yaml
http:
  pattern: /app/
  rewrite:
    prefix: true
    location: true
```

For example, `/app/users?q=1` is dispatched as `/users?q=1`. Query, Host, and
request headers otherwise retain their existing behavior.

Both `prefix` and `location` are ordinary booleans and default to false in the
kernel. When `prefix` is enabled, HTTP RPC and proxy transports receive a
kernel-owned `X-Forwarded-Prefix` header. When `location` is also enabled, the
kernel prepends the removed prefix to root-relative downstream `Location`
response headers. Relative, scheme-relative, and absolute locations are
unchanged. `location: true` is invalid without `prefix: true`. The root pattern
`/` has no removable mount prefix, so enabling these rules there is a no-op.

## Kernel package boundaries

The root `internal/service` package is only the composition root and public
facade. Runtime implementation is split by ownership:

```text
service.Manager
├── supervisor  discovery state and start/stop transitions
│   ├── catalog bundle scanning and info.yaml validation
│   └── runner  go-plugin, WASM/gRPC, inherited FD and manifest loading
├── host        KV, Params, messages and authenticated Host capabilities
├── binding     owner-scoped registration transaction coordinator
│   ├── route      conflicts, matching and HTTP dispatch
│   ├── transport  static, RPC and reverse-proxy endpoints
│   └── socketio   namespaces and event dispatch
└── registry    published running-service read model
```

All subsystems depend on the backend-neutral `spec` package. gRPC and WASM
protobuf conversion is isolated under `adapter/grpc` and `adapter/wasm`.
`instance.Instance` is the only shared runtime session: routing sees it through
the narrow `spec.Endpoint` interface, while process handles remain captured by
the runner's cleanup callback.

`binding.Controller` is the only component allowed to coordinate routes and
transports. The two registries do not refer to each other. It serializes
cross-resource mutations, prevents removal of an in-use transport, publishes
the resulting service projection, and performs explicit route-then-transport
cleanup when the supervisor stops an owner.

## File capabilities

Each WASM or gRPC runtime receives its own Host file session before Register.
It owns opaque file handles, revokes new calls immediately, and closes handles
during startup rollback, exit, stop or restart cleanup. Cleanup honors the
caller's close deadline while draining outstanding disk operations. An old callback cannot access a newer session's handles.
The adapters share the same unary protobuf operations and backend. Named paths
are confined with `os.Root`; a single-file volume cannot follow a symbolic link
into a sibling. A volume root itself must not be a symbolic link. Symlinks
inside a directory volume are allowed only when their target stays inside it.

The file session reads a consistent live snapshot of grants, host paths and
RunAsUser for each new open or path operation. An open handle keeps its file and
identity. Direct operations on distinct handles can run concurrently; operations
on one handle are serialized. Cross-user Unix helpers serialize their pipe
requests, and idle helpers are reclaimed when switching identities.

A first Content access streams a copy into private temporary storage. The
runtime's executable/static source root stays separate, so API writes cannot
persist into an unpacked development package. The copy is session state, not a
live view of subsequent source edits. Same-user named-volume access does not
copy Content or launch a helper. Cross-user named-volume helpers also launch
without copying Content.

[File API details and integration checks](service-files.md).
