# arupa/internal/service/adapter/wasm

Adapter between the WASM wire contract in `servicesdk/wasm/proto` and the
backend-neutral `spec` / `host` / `files` types. The shared design, the
generator and the regeneration workflow are described in
[../README.md](../README.md).

## Responsibilities

- `Conn` (pointer type): implements `spec.Conn` over `wasmpb.Service`.
  Calls are serialized with a mutex because a WASM instance is not
  reentrant. `Register` is hand-written (no inherited listeners or broker id).
- `NewHostFunctions(api, source) wasmpb.Host`: the Host implementation
  imported by the module, with the caller identity fixed by the kernel.

## Not responsible for

- Loading the module or wazero setup, and proc-exit reporting (`runner`).
- Policy, routing or file semantics (`host`, `files`).

## Files

- `adapter.go` (hand-written), `doc.go` (package doc and `go:generate`).
- `zz_generated.go`: **generated**, do not edit. Rendered from
  `../internal/gen/zz_generated.go.tmpl` by `make generate`
  (`go generate ./internal/service/adapter/...`); change the template instead.

## Dependencies

Imports: `internal/service/files`, `internal/service/host`,
`internal/service/spec`, `servicesdk/wasm/proto`.

Imported by: `runner`.

## Related

- [../README.md](../README.md), [../grpc/README.md](../grpc/README.md),
  [../../host/README.md](../../host/README.md), [../../files/README.md](../../files/README.md)
