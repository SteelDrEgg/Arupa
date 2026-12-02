# internal/logx

`logx` builds the process-wide structured logger (`log/slog`) from the log
settings in the configuration. It is a single function in one file.

## Responsibilities

- `New(cfg conf.LogConfig, output io.Writer) *slog.Logger`: returns a JSON
  handler, or a text handler when `cfg.Format` is `text` (case-insensitive).
- Level parsing: `cfg.Level` is parsed with `slog.Level.UnmarshalText` (`debug`,
  `info`, `warn`, `error`, optionally with offsets). Empty or unparsable
  values fall back to `info`.
- Source locations (`AddSource`) are enabled only at debug level or below.

## Not responsible for

- Validating `[Log]` values: `internal/conf` rejects invalid ones at load time.
- Choosing the output stream, installing the default logger or changing the
  level at runtime: `cmd` calls `logx.New(..., os.Stdout)` once for a bootstrap
  logger and once after the config is loaded.
- Adding context: each trust boundary adds `component` and `from`
  attributes (for example `component=kernel`, `from=server`).

## Key types and entry points

`logx.New` only.

## Dependencies

Imports `internal/conf` (for `LogConfig`) and the standard library. Used by
`cmd`.

## Behavior and invariants

- Never returns nil and never fails; invalid input degrades to JSON/info.
- A changed `[Log]` configuration, including through `PATCH /api/log/*`, is
  persisted but not applied until the process restarts.

## Related

- [cmd](../../cmd/README.md), [internal/conf](../conf/README.md)
- [kernel configuration](https://docs.arupa.dev/docs/arupa/v0/en/kernel/config-kernel) (the `[Log]` table)
