# internal/service/adapter

The kernel talks to services through two transports, and each has an adapter
that converts between the wire types and the backend-neutral contracts in
`internal/service/spec`, `internal/service/host` and `internal/service/files`.

| Package   | Transport                  | Protobuf types                 |
|-----------|----------------------------|--------------------------------|
| `grpc/`   | gRPC subprocess (go-plugin) | `servicesdk/grpc/proto` (protoc-gen-go + go-grpc) |
| `wasm/`   | WASM module                | `servicesdk/wasm/proto` (knqyf263 protoc-gen-go-plugin) |

## Why two adapters

Both are compiled from the same `proto/panel.proto`, but by different
generators, so they produce distinct Go types with identical message names and
getters. Go cannot abstract over them, so the conversion code would otherwise
be written twice.

## Generated vs hand-written

`zz_generated.go` in each package is rendered from a single template,
`internal/service/adapter/internal/gen/zz_generated.go.tmpl`, by the generator in the same directory (`internal/gen`, relative to this folder). It contains everything
that is identical apart from the proto package and receiver:

- the Host methods (KV, params, emit, service messages, transport and route
  registration, log, and all file operations);
- proto to spec conversion helpers (transports, routes, headers, users,
  registration replies, error strings, file helpers);
- the request/response conversions used by `Conn`.

`adapter.go` in each package stays hand-written because it is genuinely
different:

- `grpc`: `Conn` is a value type that carries the go-plugin broker;
  `hostServer` embeds `UnimplementedHostServer`; `StartHostBroker`.
- `wasm`: `Conn` is a pointer type that serializes calls with a mutex because
  a WASM instance is not reentrant; `NewHostFunctions`; `hostFunctions` is a
  value receiver.

`Register` is also hand-written in both, since the gRPC request carries
inherited listeners and a host broker id and the WASM one does not.

Per-target differences (package, proto import, alias, receiver type) are the
`params` table in `internal/gen/main.go`.

## Regenerating

After changing `proto/panel.proto`, run:

```
make proto
```

which runs protoc for both SDKs and then `make generate`
(`go generate ./internal/service/adapter/...`). Run `make generate` alone after
editing the template or the generator. A proto change that breaks a
conversion shows up as a compile error in the generated file; fix the template,
not the output.

## Rule

Never edit `zz_generated.go` by hand. Change the template and regenerate;
hand edits are overwritten.
