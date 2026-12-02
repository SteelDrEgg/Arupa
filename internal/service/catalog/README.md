# arupa/internal/service/catalog

Discovers service packages in the service directory and validates their
`info.yaml` without starting any runtime or executing service code. It also
publishes the discovered metadata to the `sys` KV namespace.

## Responsibilities

- Scan a directory for `.plg` archives and, when allowed, unpacked package
  directories.
- Read and validate `info.yaml` (from the archive or the directory).
- Publish and unpublish `service/catalog/<name>`.

## Not responsible for

- Loading or running a package, checksum verification and manifest parsing
  (`runner`).
- Deciding which discovered services start (`supervisor`).

## Key types and entry points

- `DiscoveredService{Name, Version, Type, ContractVersion, Command, Metadata,
  PackagePath}`.
- `New(SystemStore, *slog.Logger) *Catalog`.
- `(*Catalog).Discover(dir, allowUnpacked) ([]DiscoveredService, error)`.
- `(*Catalog).Publish(DiscoveredService)`, `Unpublish(name)`.
- `ReadInfo(path) (DiscoveredService, error)`: used by `runner` to re-read
  metadata at load time.
- `SystemStore`: `SystemSet`, `SystemDelete`.

## Dependencies

Imports: `internal/errs`, `internal/service/host` (for `SysNamespace`),
`internal/service/spec`; third party `go-plugin` (for `Info`) and `yaml.v3`.

Imported by: `runner`, `supervisor`, and the root package.

## Behavior and invariants

- `service/catalog/<name>` holds `json.Marshal(DiscoveredService)` and has
  **no JSON tags**: keys are the Go field names (`Name`, `Version`, `Type`,
  `ContractVersion`, `Command`, `Metadata`, `PackagePath`). This is a public
  contract; do not add tags or rename fields.
- `Discover`: a missing directory is logged and yields no services and no
  error. Entries are sorted by path. Directories are considered only with
  `allowUnpacked`; files must end in `.plg`. A package that fails validation is
  logged and skipped; on a duplicate `Name` the first (by sorted path) wins.
- Validation (`info.yaml`): `Name` and `Version` non-empty, `Type` one of
  `static`/`grpc`/`wasm`, `ContractVersion == spec.ContractVersion`, and
  `Command` required for non-static types. An archive without a top-level
  `info.yaml` fails as a missing `Name`.
- OS and parser errors are kept in `Cause` so host paths never reach clients.

## Errors

- `service.scan_failed` (`KindInternal`, 500): the directory cannot be read.
- `service.package_invalid` (`KindFailed`, 502): unreadable or malformed
  package or `info.yaml` (returned by `ReadInfo`; `Discover` logs it instead).

## Related

- [../host/README.md](../host/README.md), [../runner/README.md](../runner/README.md),
  [../supervisor/README.md](../supervisor/README.md), [../README.md](../README.md)
- [../README.md](../README.md): service package map
