# arupa/internal/service/adapter/internal/gen

A small `package main` code generator that renders `zz_generated.go` for the
gRPC and WASM adapters from one embedded template,
`zz_generated.go.tmpl`, so the two adapters cannot drift apart. See
[../../README.md](../../README.md) for what the generated code contains and
why.

## Responsibilities

- Render the template with per-target parameters (`Package`, `ProtoImport`,
  `PB` alias, `Recv`, `RecvType`) from the `targets` table in `main.go`:
  `grpc` (`*hostServer`) and `wasm` (`hostFunctions`).
- Format the result with `go/format` and write it.

## Not responsible for

- Hand-written adapter code (`adapter.go` in each adapter package).
- Generating protobuf code (`make proto`).

## Usage

Invoked through each adapter's `//go:generate go run ../internal/gen -target
<grpc|wasm>`. From the repository root run `make generate` (or `make proto`,
which calls it). Flags: `-target` (required) and `-out` (default
`zz_generated.go`). The output starts with `Code generated ... DO NOT EDIT.`

## Dependencies

Standard library only; no other `internal` package imports it (it is a
command).

## Invariants

- Never edit `zz_generated.go`; change the template or the `targets` table and
  regenerate. A compile error after a proto change is fixed in the template.
- A new adapter target needs an entry in `targets` and a `go:generate` line.

## Related

- [../../README.md](../../README.md), [../../grpc/README.md](../../grpc/README.md),
  [../../wasm/README.md](../../wasm/README.md)
