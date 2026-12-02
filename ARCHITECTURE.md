# Architecture

This document is for kernel maintainers. It describes how the packages fit
together; each package README holds the details of its own implementation.
User-facing contracts (configuration keys, HTTP API, service package format)
live on the docs site, <https://docs.arupa.dev/>, not in this repository.

The kernel is a single Go process (`cmd`) that authenticates users, exposes a
management HTTP API under `/api/`, and hosts service packages (`.plg`
archives or unpacked directories) of three runtimes: `static`, `wasm` and
`grpc`. Services register transports and routes and are reached through the
same HTTP mux as the kernel's own endpoints.

## Package layering

```text
cmd
 ├─► web ─► admin ─► service (root) ─► service/* subpackages
 │            │            │
 │            └────────────┴─► auth ─► conf ─► netx ─► errs
 ├─► logx ─► conf                  └─► access
 └─► service/files (helper entry), service/spec
```

Dependency direction is strictly downward (verified with
`go list -f '{{.ImportPath}}: {{join .Imports " "}}' ./...`):

| Level | Packages | Imports (kernel packages) |
| --- | --- | --- |
| 0 | `errs`, `access` | none (standard library only) |
| 1 | `netx` | `errs` |
| 2 | `conf` | `errs`, `netx` |
| 3 | `logx`, `auth` | `logx` -> `conf`; `auth` -> `access`, `conf`, `errs`, `netx` |
| 4 | `service/*` subpackages | see [internal/service](internal/service/README.md); `spec` imports only `access` |
| 5 | `service` (root) | `conf`, `errs`, `netx`, all subpackages |
| 6 | `admin` | `auth`, `conf`, `errs`, `netx`, `service`, `service/spec` |
| 7 | `web` | `admin`, `auth`, `conf`, `errs`, `netx`, `service` |
| 8 | `cmd` | everything above |

Rules worth enforcing in review:

- `errs` and `access` are leaves. `spec` depends only on `access`.
- The service root package is the only package under `internal/service` that
  imports `conf`; subpackages receive configuration as `spec` values or
  injected functions, and never import the root.
- `conf` knows nothing about auth or services. Every other package reads
  configuration through `conf` getters (which return copies); there is no
  second long-lived configuration tree.
- `web` is the only package that registers management routes; it contains no
  business logic. `admin` builds `conf` operations and drives the service
  manager; it knows no HTTP.
- Inside `service/`, only `binding` coordinates `route` and `transport`, which
  never refer to each other. See [internal/service](internal/service/README.md).

Package map: [internal/README.md](internal/README.md).

## Request path

`cmd/server.go` builds one `http.ServeMux` and wraps it:

```text
client
  -> logHTTPRequests         cmd/http_log.go: one access-log record per request
  -> auth.WithUser           authenticate once (cookie arupa-auth, then Authorization)
  -> auth.RouteAccess        top-level Route.Allow rules (longest path, method-aware)
  -> http.ServeMux
       /socket.io/           global Socket.IO server; namespaces are added by services
       /api/login|logout|check-auth     web login handlers
       /api/<domain>/...     web.management(): auth.RequireAuth -> [API] capability
                             gate -> 1 MiB body limit -> admin -> conf / service
       /api/kernel/...       version and reload (auth required, not capability-gated)
       /api/ (fallback)      404 api.not_found for any unmatched /api/ request
       /  (fallback)         service.Manager.ServeHTTP -> route registry
                             -> access policy -> transport (static / HTTP RPC / proxy)
```

- `/api/` and `/socket.io/` are reserved (`web.ReservedHTTP`), handed to the
  service manager at construction; service routes under them fail with
  `route.reserved`.
- A disabled `[API]` capability answers exactly like an unknown path
  (404 `api.not_found`), after authentication has succeeded.
- A wrong method on a kernel path reaches the `/api/` catch-all (404, not 405).
- Service routes use longest-pattern matching; a matched pattern with the
  wrong method gives 405 with `Allow`. Configured `Pages` entries for 401 and
  404 turn browser HTML failures into a 303 redirect.
- Socket.IO authenticates in the handshake (`auth.AuthenticateSocketIO`) with
  the same token sources as HTTP; per-namespace and per-event policy is
  enforced by `service/socketio`.

## Startup and shutdown

`cmd/main.go` and `cmd/server.go`:

1. `files.ServeHelper`: if the process was re-executed as the private file
   helper (`--arupa-file-helper`), serve that role and return.
2. Install a bootstrap JSON logger; parse flags (`-config`, `-user`/`-password`,
   `-version`, `-help`). `-user` mode writes the user through `conf.Update`
   and exits without starting a server.
3. `conf.LoadConfig`: a missing file is created empty. An invalid file prints
   every problem to stderr and exits 2 (`errs.ExitCode`; other fatal errors
   exit 1).
4. Replace the bootstrap logger with `logx.New(conf.GetLog())`.
5. `runServer`: mux with Socket.IO and login routes; `service.NewManager`;
   `admin.New` capturing the applied `Listen`/`TLS`/`Log` (for
   `requires_restart`); `StartConfig`, `StartService`, `StartKernel`,
   `StartAPIFallback`; `Manager.LoadConfigured` (scan and auto-start; failure
   is logged, not fatal); wrap the mux; optional in-memory self-signed TLS;
   listen.
6. Signals: `SIGHUP` reloads the configuration and keeps running.
   `SIGINT`/`SIGTERM` call `Server.Shutdown` with a 5 s timeout; the deferred
   `Manager.Close()` then cancels startup and retry timers, stops every
   service and joins cleanup errors.

`Listen`, `TLS` and `Log` are read once at startup; changing them needs a
restart. Details: [cmd](cmd/README.md).

## Configuration reload flow

`config.toml` is the only persistent state; `conf` holds the validated
in-memory copy.

- Trigger: `SIGHUP` or `POST /api/kernel/reload` call `conf.Reload()`:
  decode strictly, validate the whole file (all problems collected), publish
  only if valid. On failure the current configuration stays and the error is
  logged or returned (`config.*` codes).
- Management writes go through `admin` -> `conf.Update(ops...)`: take the
  `<config>.lock` file lock, re-read and validate the file on disk, apply the
  JSON Pointer operations to a copy and to a layout-preserving TOML document,
  atomically replace the file (temp file, fsync, rename), then publish the
  copy. The CLI `-user` mode uses the same path, so it is serialized with a
  running kernel.
- Consumers see changes at their own boundary: auth and route checks on the
  next request; service scans, loads, file opens and starts as they happen.
  Nothing pushes configuration into a running component. The table is in
  [internal/conf](internal/conf/README.md).

## Error model

`internal/errs` defines `*errs.Error{Kind, Code, Message, Field, Pos, Details,
Cause}`. The kind fixes the HTTP status, the generic code and the CLI exit
code; the dotted `Code` (for example `config.invalid_value`) is the stable
client contract.

- HTTP: `netx.WriteErr` renders `{success:false, message, code, field?,
  details?}`. `KindInternal` always answers 500 `internal error`; `Cause` and
  file positions never leave the process.
- CLI: `errs.Fprint` plus `errs.ExitCode` (invalid input or configuration
  exits 2, everything else 1).
- Packages construct errors with their own codes (`conf/errors.go`,
  `service/spec/codes.go`, `web`, `admin`, `auth`) and pass `*errs.Error`
  through unchanged. Messages must not contain host paths or secrets.
- Adding a code means updating the package README table and the docs-site
  page `kernel/api-errors`.

## Code generation

| Command | What it does |
| --- | --- |
| `make tools` | Installs `protoc-gen-go`, `protoc-gen-go-grpc`, `protoc-gen-go-plugin` |
| `make proto` | Regenerates `servicesdk/grpc` and `servicesdk/wasm` from `proto/panel.proto`, then runs `make generate` |
| `make generate` | `go generate ./internal/service/adapter/...`: writes `zz_generated.go` in `adapter/grpc` and `adapter/wasm` via `adapter/internal/gen` |

`make build` depends on `make proto`, so a build needs `protoc` and the
plugins installed. After editing `proto/panel.proto`, run `make proto` and
review the generated diff. Generated files are not edited by hand. See
[proto](proto/README.md), [servicesdk](servicesdk/README.md) and
[adapter](internal/service/adapter/README.md).

## Where to read next

| Topic | README |
| --- | --- |
| Process wiring, flags, access log | [cmd](cmd/README.md) |
| Configuration persistence and validation | [internal/conf](internal/conf/README.md) |
| Management API layers | [internal/web](internal/web/README.md), [internal/admin](internal/admin/README.md) |
| Service lifecycle and loading | [internal/service](internal/service/README.md), [supervisor](internal/service/supervisor/README.md), [runner](internal/service/runner/README.md) |
| Routing, rewrite, transports | [route](internal/service/route/README.md), [httprewrite](internal/service/httprewrite/README.md), [transport](internal/service/transport/README.md) |
| Host file API | [internal/service/files](internal/service/files/README.md) |
