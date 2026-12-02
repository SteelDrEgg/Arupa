# arupa/internal/service/files

Backend for the Host file API: session-scoped, volume-confined binary file
access for WASM and gRPC services. One `Session` belongs to exactly one
runtime incarnation and owns opaque file handles, per-identity endpoints and a
private copy of the package `Content`, made in full on first Content access.
The user-facing contract (operations, modes, limits, failure behavior) is on
the docs site: [volumes](https://docs.arupa.dev/docs/arupa/v0/en/service/volume).

## Responsibilities

- Resolve a volume alias to a host root from a live configuration snapshot
  and confine every path with `os.Root`.
- Execute the operations: `ListVolumes`, `OpenFile`, `ReadFile`, `WriteFile`,
  `CloseFile`, `StatFile`, `StatPath`, `ResizeFile`, `SyncFile`, `ReadDir`,
  `Mkdir`, `Remove`, `Rename`.
- Enforce limits and handle ownership; revoke and clean up on shutdown.
- Run file operations as another OS user through a private helper process
  (Unix only), and copy `Content` into private temporary storage on first use.

## Not responsible for

- Protobuf conversion and authentication (`adapter/*`, `host`).
- Reading configuration; the owner passes a `config func() (volumes, runAsUser)`.
- Mounting volumes into WASI or implementing `io` interfaces for services.

## Key types and entry points

- `Request` / `Reply` (also the helper's wire protocol), `Position`, `Info`,
  `Error{Code, Message}`.
- Limits: `MaxChunk = 1 MiB`, `MaxHandles = 128`, `MaxDirEntries = 1024`.
- Error codes (shared with the protocol's `FileErrorCode`): `NotFound`,
  `PermissionDenied`, `AlreadyExists`, `InvalidArgument`, `TooLarge`,
  `IOError`, `Closed`, `Unsupported`, `ResourceExhausted` (values 1..9 in
  that order).
- `NewSession(config, tempBase)`, `SetContent(source)` (before Register),
  `Do(ctx, Request) Reply`, `Revoke()`, `Close()`, `CloseContext(ctx)`.
- `ServeHelper(args) bool`: the helper subprocess entry point
  (`--arupa-file-helper [content]`), to be called before normal CLI setup.

## Dependencies

Imports: standard library only (no other `internal` package).

Imported by: `host`, `adapter/grpc`, `adapter/wasm`, `runner`.

## Behavior and invariants

- Limits: read/write chunk and `Length` at most 1 MiB; at most 128 open
  handles per session (counting in-flight opens) and at most 128 identity
  endpoints; paths at most 4096 bytes. ReadDir returns sorted pages of at most
  1024 entries with a name continuation cursor (`After` / `NextAfter`) and keeps
  one page in memory.
- Handles are opaque strings `<session nonce>-<seq>`; a stale or foreign
  handle returns `Closed`. `Revoke` rejects new calls immediately (even while
  slow disk IO is in flight); `CloseContext` then waits for outstanding
  operations (`life` write lock), closes endpoints, clears handles and removes
  the temp copy. A failed cleanup is retried by the next `Close`.
- Configuration (volumes and RunAsUser) is read for each new open or path
  operation. An open handle keeps its endpoint (and thus identity). Only
  aliases granted to the service are addressable; the empty alias is the
  `Content` copy.
- Operations on one handle are serialized; distinct handles run
  concurrently. Cross-user helper calls are serialized per helper (gob
  over pipes); idle endpoints are reclaimed when switching identity.
- `Content` is copied in full, on the first Content access (not file by file),
  into a private session directory under the session temp base (the
  configured `ServiceTempDir`, or the OS temp dir when none): files `0600`,
  dirs `0700`, owned by the identity selected at that moment. Symlinks and
  special files in Content are rejected (`Unsupported`). Source edits are never
  mirrored and writes never touch the archive, the unpacked source or the
  runtime's static asset root. Same-user named-volume access and cross-user
  named-volume helpers do not copy Content.
- Errors are portable codes with path-free messages; `fileError` strips
  `PathError`/`LinkError` paths. `WriteFile` returns bytes written even on
  error. `EOF` is a reply flag, not an error. `Request.Root` and `ID` are
  assigned by the kernel and ignored from services.
- Non-Unix builds (`identity_other.go`): a non-empty RunAsUser fails with
  `Unsupported`; helper launch is unavailable. `cmd/main.go` calls
  `ServeHelper` first so the kernel binary doubles as the helper.

## Confinement and identity details

- Every named path is resolved with `os.Root`; paths use `/`, may not be
  absolute, contain `..`, colons or backslashes. A volume root may not itself
  be a symbolic link; symlinks inside a directory volume are allowed only when
  the target stays inside it. A single-file volume (a missing root is treated
  as one so creating modes can create it) requires an empty or `.` path and
  refuses to follow a symlink into a sibling. Hard-link semantics and OS
  mounts are untouched.
- Positions: `START` or `END` base plus signed offset, END resolved against
  the length at that operation; negative results and overflow are invalid.
  Append uses `O_APPEND` and rejects an explicit position; reads always need a
  position. `ResizeFile` needs a writable handle. New files are `0666`, new
  directories `0777`, filtered by the umask.
- Cross-user (Unix): the kernel binary re-executes itself with
  `--arupa-file-helper [content]`; the helper switches to the target real
  UID, GID and supplementary groups (needs privileges), keeps the open files,
  and speaks the gob `Request`/`Reply` protocol over pipes. Calls on one
  helper are serialized; idle helpers are reclaimed on identity switches. The
  kernel's own identity is served directly without a helper. Windows
  rejects a non-empty RunAsUser with `Unsupported`.
- Revoke ordering on stop, exit or rollback: `Revoke` flips the closed flag so
  new calls fail at once; `CloseContext` then drains in-flight operations
  (honoring the caller's deadline), closes endpoints and handles, removes the
  Content copy and retries on the next `Close` if cleanup failed. Handle ids
  embed a per-session random nonce, so a callback of an older session cannot
  address a newer session's handles.
- Writes are direct (no temp file, no rollback); a short write returns the
  count and an error. Cancellation of OS operations is not guaranteed, so a
  timeout can leave the outcome unknown and append must not be retried
  blindly.

## Integration checks

The shared SDK fixture (`arupa-sdk/golang/testdata/files`: `grpc.go`,
`wasm.go`, `scenario.go`) exercises the whole file API through a real service.
Build both variants into a scratch directory:

```sh
go build -o "$SCRATCH/arupa-file-fixture" ./testdata/files
CGO_ENABLED=0 GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared \
  -o "$SCRATCH/arupa-file-fixture.wasm" ./testdata/files
```

Run them from `arupa-sdk/golang`, with `$SCRATCH` being a scratch directory of
your choice. Package the binaries as a gRPC and a WASM service, grant a volume
and run the scenario against a kernel. The scenario covers a 5 GiB sparse
file, binary chunks, tail access, append, exclusive creation, error codes,
metadata, directories and Content cleanup. Cross-user behavior needs root.

Note: the kernel tree currently contains no Go test files, so the former
`TestFileSDKIntegration` (driven by `ARUPA_TEST_FILE_GRPC` and
`ARUPA_TEST_FILE_WASM`) and the unit tests for confinement, handle limits and
IPC no longer exist here; reinstate them rather than relying on the old
`go test` commands.

## Errors

This package does not produce `*errs.Error`. It returns `files.Error` values
inside `Reply.Error` with the codes above; adapters map them to the wire
`FileErrorCode`.

## Related

- [../host/README.md](../host/README.md), [../adapter/README.md](../adapter/README.md),
  [../runner/README.md](../runner/README.md)
- [../README.md](../README.md): service package map
