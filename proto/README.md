# proto

`proto` holds the single protobuf contract between the kernel and its
services: `panel.proto`, package `arupa.service.v2` (contract version 2).
Both the gRPC adapter and the WASM adapter are generated from this one file,
so a change here is a change of the service ABI.

## Responsibilities

- Define the `Service` interface a service implements (`Register`,
  `HandleHTTP`, `HandleSocketEvent`, `HandleServiceMessage`).
- Define the `Host` interface the kernel exposes to services: KV store
  (`KVGet/Set/Delete/List`), params (`GetParams`, `PatchParams`), `Emit`,
  `SendServiceMessage`, transport and route registration
  (`RegisterTransport`, `UnregisterTransport`, `RegisterRoutes`,
  `UnregisterRoutes`), `Log`, and the host file API (`ListVolumes`,
  `OpenFile`, `ReadFile`, `WriteFile`, `CloseFile`, `StatFile`, `ResizeFile`,
  `SyncFile`, `StatPath`, `ReadDir`, `Mkdir`, `Remove`, `Rename`).
- Define the message types: `HTTPRequest`/`HTTPResponse`, `SocketEvent`,
  `Transport` (static, HTTP, Socket.IO, proxy), `Route` (HTTP and Socket.IO
  routes with `AccessPolicy` and `RewriteRule`), `RegisterRequest`
  (instance id, params, inherited listeners, host broker id), file messages
  and error codes.
- Mark the interfaces for the WASM generator with `// go:plugin type=plugin
  version=2` on `Service` and `// go:plugin type=host` on `Host`.

## Not responsible for

- Any behavior: the kernel side lives in `internal/service/adapter/*`, `host`
  and `files`. See [internal/service](../internal/service/README.md).
- Generated code: [servicesdk](../servicesdk/README.md).
- Semantics of the file API: [internal/service/files](../internal/service/files/README.md) (implementation) and [volumes](https://docs.arupa.dev/docs/arupa/v0/en/service/volume) (user contract).

## Key types and entry points

- `service Service` (kernel calls the service) and `service Host` (service
  calls the kernel).
- `Transport` and `Route`, which together describe what a service serves.
- File operations are unary and binary; each read or write is bounded to 1 MiB;
  the empty volume name is the service's private Content copy.
- `SocketEvent` is marked in the file as to be deprecated.

## Dependencies

No imports. The generated Go packages `servicesdk/grpc/proto` and
`servicesdk/wasm/proto` (both Go package name `servicev2`) are imported by
`internal/service/adapter/grpc`, `adapter/wasm` and `internal/service/runner`.

## Behavior and invariants

- Regenerate with `make proto` (needs `protoc` on `PATH`; `make tools`
  installs `protoc-gen-go`, `protoc-gen-go-grpc` and `protoc-gen-go-plugin`).
  It runs `proto-grpc` and `proto-wasm`, then `make generate`
  (`go generate ./internal/service/adapter/...`).
- `protoc` is invoked from the repository root with `-I.` and the path
  `./proto/panel.proto`, with `paths=source_relative`, so output lands in
  `servicesdk/{grpc,wasm}/proto/`.
- The file's `go_package` option points at an external module path
  (`github.com/SteelDrEgg/arupa-sdk/...`); it only determines the Go package
  name `servicev2`, not where the files are written here.
- `package arupa.service.v2` and `ContractVersion: 2` in package manifests identify the
  contract generation; incompatible wire changes belong to a new contract version.
- After changing the proto, a conversion that no longer compiles shows up in
  the adapters' generated files; fix the template in
  `internal/service/adapter/internal/gen`, not the output.

## Related

- [servicesdk](../servicesdk/README.md), [internal/service/adapter](../internal/service/adapter/README.md)
- [ARCHITECTURE.md](../ARCHITECTURE.md), [internal/service](../internal/service/README.md), [internal/service/files](../internal/service/files/README.md)
