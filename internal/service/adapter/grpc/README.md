# arupa/internal/service/adapter/grpc

Adapter between the gRPC (go-plugin subprocess) wire contract in
`servicesdk/grpc/proto` and the backend-neutral `spec` / `host` / `files`
types. The shared design, the generator and the regeneration workflow are
described in [../README.md](../README.md).

## Responsibilities

- `Conn` (value type): implements `spec.Conn` over `grpcpb.ServiceClient` and
  carries the go-plugin `GRPCBroker`. `Register` is hand-written because the
  request carries inherited listeners and the host broker id.
- `hostServer`: implements the Host gRPC service by delegating to
  `host.API`, with the caller identity (`source`) fixed by the kernel.
- `StartHostBroker(broker, api, source) (id, stop, err)`: serves the Host API
  on a broker stream and returns the id passed in `RegisterRequest`.

## Not responsible for

- Process launch and the handshake (`runner`, go-plugin).
- Policy, routing or file semantics (`host`, `files`).

## Files

- `adapter.go` (hand-written), `doc.go` (package doc and `go:generate`).
- `zz_generated.go`: **generated**, do not edit. Rendered from
  `../internal/gen/zz_generated.go.tmpl` by `make generate`
  (`go generate ./internal/service/adapter/...`); change the template instead.

## Dependencies

Imports: `internal/service/files`, `internal/service/host`,
`internal/service/spec`, `servicesdk/grpc/proto`, go-plugin and grpc.

Imported by: `runner`.

## Notes

`StartHostBroker` returns a no-op stop function; the broker closes the Host
streams when the service client is unloaded.

## Related

- [../README.md](../README.md), [../wasm/README.md](../wasm/README.md),
  [../../host/README.md](../../host/README.md), [../../files/README.md](../../files/README.md)
