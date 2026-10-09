# Host file API

WASM and gRPC share unary protobuf operations for binary files. This API does
not mount volumes in WASI or implement standard library IO interfaces.

| Operation | Behavior |
| --- | --- |
| ListVolumes | Sorted, granted named aliases; excludes the empty Content alias |
| OpenFile | Select volume, relative path and mode; returns an opaque session handle |
| ReadFile | Explicit position and length; returns bytes, EOF and structured error |
| WriteFile | Explicit position, except append requires its absence; returns bytes written even on file error |
| CloseFile | Close and invalidate the handle |
| StatFile / StatPath | Name, size, directory flag and modification timestamp |
| ResizeFile | Set total size; truncate tail or extend with zeros |
| SyncFile | Request OS flush; no implicit per-write fsync |
| ReadDir | Sorted pages of up to 1024 entries, with a name continuation cursor |
| Mkdir | Create directory, optionally including parents |
| Remove | Delete file or empty directory |
| Rename | Move within one directory volume; native replacement rules apply |

Read/write chunks are limited to 1 MiB and a runtime session may hold at most
128 files. Reuse handles for large files to avoid repeated opens and permission
resolution. File size and positions are signed 64-bit values. ReadDir scans
using a bounded buffer and keeps only one page in memory. Directory mutation
between pages can skip or repeat entries.

`FilePosition` contains `base` (START or END) and a signed `offset`. START uses
the beginning of the file; END uses its current length on that operation.
Negative END offsets support tail access, and reads always proceed forward.
Positions below zero and arithmetic overflow are invalid. Concurrent external
changes are accepted; there is no snapshot or lock against external writers.

| Mode | Read | Write | Creation | Existing content |
| --- | --- | --- | --- | --- |
| r | yes | no | must exist | preserved |
| r+ | yes | yes | must exist | preserved |
| w | no | yes | create if missing | truncated |
| w+ | yes | yes | create if missing | truncated |
| a | no | append | create if missing | preserved |
| a+ | yes | append | create if missing | preserved |
| x | no | yes | exclusive new file | fail if present |
| x+ | yes | yes | exclusive new file | fail if present |

Append uses O_APPEND and rejects an explicit write position. Other writes
require a position. Reads always require a position, including a+. ResizeFile
requires a writable handle and changes total length; it never removes an
interior range. New files use mode 0666 and directories 0777, filtered by the OS
umask. Content's private copy uses 0600 files and 0700 directories and is owned
by the selected identity on first access.

Volume paths and RunAsUser come from a single live configuration snapshot.
Only declared aliases granted to this service are addressable, plus the implicit
empty alias for Content. Directory roots must exist. A missing root is treated
as a single-file volume, allowing creating modes to create it. For a single-file
volume, the path must be empty or `.`. Paths use `/` on every platform, cannot
contain parent components, absolute paths, colons or backslashes, and are
confined through os.Root. Volume roots cannot be symbolic links. This does not
virtualize OS mounts or change normal hard-link semantics.

Content is copied lazily, with bounded memory, into a private session directory.
Writes never modify the archive, the unpacked source, or the runtime's static
asset root. Subsequent source edits are not mirrored into that copy. Shutdown
removes the temporary copy and closes outstanding files, including rollback
after a failed Register. Restart creates a fresh session and opaque handles.

Open handles keep the original descriptor, mode and identity across config
updates. Unix cross-user operations run in a small helper with real UID, GID
and supplementary groups; they require OS privileges. Helpers retain open
files and add a binary pipe request/response to each operation. Operations on
the same helper are serialized. The current kernel identity accesses files
directly. Windows currently rejects non-empty RunAsUser with UNSUPPORTED; the
file backend and SDK are cross-compiled for Windows. The full kernel still has
an existing Windows build dependency on renameio's Unix-only WriteFile.

Writes are direct, with no automatic temporary destination or rollback. Short
writes return a count and error. File errors use portable codes and messages;
raw host paths and descriptors are not returned. EOF is separate from errors.
OS operation cancellation is not guaranteed: a timeout can leave the outcome
unknown, so callers must choose retry/integrity behavior themselves. Append
must not be retried automatically after an uncertain outcome.

## Integration checks

From arupa-sdk/golang, build the shared fixture:

```sh
go build -o /tmp/arupa-file-fixture ./testdata/files
CGO_ENABLED=0 GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared \
  -o /tmp/arupa-file-fixture.wasm ./testdata/files
```

From the kernel repository, exercise both full runtime/SDK/protobuf paths:

```sh
ARUPA_TEST_FILE_GRPC=/tmp/arupa-file-fixture \
ARUPA_TEST_FILE_WASM=/tmp/arupa-file-fixture.wasm \
go test ./internal/service/runner -run TestFileSDKIntegration -v
go test -race ./internal/service/files ./internal/conf ./internal/service/instance
```

The fixture checks a 5 GiB sparse file, binary chunks, tail access, append,
exclusive creation, errors, metadata, directories and Content cleanup. Unit
tests also cover confinement, configuration inheritance/hot changes, handle
limits, session isolation, IPC and concurrent append/close. The real different
OS-user permission/ownership test runs only when the tests have root privileges.
