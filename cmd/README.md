# cmd

`cmd` is the `main` package of the `arupa` binary, the composition root of the
kernel. It parses the command line, loads `config.toml`, builds the process
logger, wires every internal package together, serves HTTP, and shuts down on
a signal. It also offers a one-shot `-user` mode that writes a user into the
config file without starting the server. Build with `make build` (output
`dist/arupa`) or run with `make run`.

## Responsibilities

- Command-line parsing (`cli.go`): `-config <path>` (default `config.toml`),
  `-user <name>` with `-password <password>` (each requires the other),
  `-help`/`-h`, `-version`. Positional arguments are rejected.
- Startup and shutdown orchestration (`main.go`, `server.go`).
- Loading the config and turning fatal errors into stderr output and an exit
  code (`config.go`).
- Creating or updating a user from the CLI (`user.go`).
- The access log middleware `logHTTPRequests` (`http_log.go`).
- The build-time version string (`version.go`, `var version = "dev"`),
  overridden by `-ldflags "-X main.version=<v>"` in the Makefile.

## Not responsible for

- Configuration parsing, validation and persistence: [internal/conf](../internal/conf/README.md).
- Authentication, sessions and route access: [internal/auth](../internal/auth/README.md).
- Management API handlers: [internal/web](../internal/web/README.md) and [internal/admin](../internal/admin/README.md).
- Service loading and lifecycle: [internal/service](../internal/service/README.md).

## Key types and entry points

- `main()`: see the sequence below.
- `runServer(logger)`: builds the mux, the service manager and the server, and
  blocks until shutdown.
- `parseCLI(args, output) (cliOptions, error)`.
- `loadServerConfig(path)`: calls `conf.LoadConfig`; on error prints it with
  `errs.Fprint` and exits with `errs.ExitCode(err)`.
- `createOrUpdateUser(configPath, username, password)`: validates input, loads
  the config, then `auth.NewUser`, which hashes and persists through `conf.Update`.
- `logHTTPRequests(logger, next)`: wraps the `ResponseWriter` in a recorder
  that keeps `Flusher`, `Hijacker`, `Pusher` and `ReaderFrom` working
  (needed for Socket.IO and proxying).

## Dependencies

Imports `admin`, `auth`, `conf`, `errs`, `logx`, `netx`, `service`,
`service/files`, `service/spec` and `web`. Nothing imports `cmd`.

## Behavior and invariants

Startup sequence (`main`):

1. `files.ServeHelper(os.Args[1:])`: if the process was re-executed as the
   private file helper (`--arupa-file-helper`), it serves that role and returns.
2. A bootstrap JSON logger (`logx.New` with empty `LogConfig`) is installed as
   the `slog` default.
3. `parseCLI`. A parse error prints `arupa: <err>` plus a hint to stderr and
   exits 2. `-help` and `-version` print and return.
4. With `-user`: `createOrUpdateUser`, log `user written to config`, return.
   The server is not started.
5. `loadServerConfig`: the kernel refuses to start on an invalid
   `config.toml`; all problems are printed to stderr (exit code 2). A missing
   file is created empty.
6. The configured logger (`conf.GetLog()`) replaces the bootstrap one.
7. `runServer`:
   1. A mux with the Socket.IO handler at `/socket.io/` and
      `web.StartLogin`.
   2. `service.NewManager` with `web.ReservedHTTP()` (`/socket.io/`, `/api/`);
      it registers the service fallback on `/`.
   3. `admin.New(manager, admin.Applied{Listen, TLS, Log})` captures the values
      in effect at start, so the API can report `requires_restart`.
   4. `web.StartConfig`, `web.StartService`, `web.StartKernel` (version and a
      reload function calling `conf.Reload`), `web.StartAPIFallback`.
   5. `manager.LoadConfigured()` scans and auto-starts services; a failure is
      logged, not fatal. Each discovered service is logged.
   6. Handler chain: `logHTTPRequests(auth.WithUser(auth.RouteAccess(mux)))`.
   7. If `TLS` is set, a fresh self-signed certificate is created in memory
      (`netx.NewSelfSignedTLSConfig`). The server listens on `Listen`.

Run loop and shutdown: `SIGHUP` reloads the config (`conf.Reload`; an invalid
file keeps the current configuration and logs the error) and keeps running.
`SIGINT`/`SIGTERM` log `shutting down` and call `srv.Shutdown` with a 5 second
timeout. The deferred `manager.Close()` then unloads services; its error is
joined into the return value. A listener error ends `runServer` with that error.

Access log: exactly one record per request after the handler returns, with
`component=kernel`, `from=http`, `method`, `path`, `status`, `duration_ms`,
`bytes_written`. Level is Error for status >= 500, Warn for >= 400, else Info.

`listen`, `TLS` and logger settings are read once at start; changing them
through the API only takes effect after a restart.

## Errors

Fatal errors go through `errs.Fprint(os.Stderr, err)` and exit with
`errs.ExitCode`: `KindInvalid` (invalid config, invalid `-user` input with
code `cli.invalid_user`) exits 2, every other kind exits 1. Command-line usage
errors exit 2.

## Related

- [internal/README.md](../internal/README.md): architecture and request flow
- [internal/conf](../internal/conf/README.md), [internal/logx](../internal/logx/README.md), [internal/errs](../internal/errs/README.md)
- [ARCHITECTURE.md](../ARCHITECTURE.md)
- User docs: [kernel configuration](https://docs.arupa.dev/docs/arupa/v0/en/kernel/config-kernel), [API errors](https://docs.arupa.dev/docs/arupa/v0/en/kernel/api-errors), [session API](https://docs.arupa.dev/docs/arupa/v0/en/kernel/api-session)
