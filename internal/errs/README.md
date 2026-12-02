# internal/errs

`errs` is the kernel's unified error model. It is a leaf package (standard
library only) used by `conf`, `auth`, `netx`, `admin`, `web` and the `service` tree.

## API

```go
type Kind uint8 // KindInternal, KindInvalid, KindUnauthenticated, KindForbidden,
                // KindNotFound, KindMethodNotAllowed, KindConflict, KindTooLarge,
                // KindFailed, KindUnavailable
func (Kind) HTTPStatus() int
func (Kind) Code() string
func (Kind) ExitCode() int
func KindForStatus(status int) Kind

type Pos struct{ File string; Line, Column int }

type Error struct {
    Kind    Kind
    Code    string   // stable dotted code, e.g. "config.invalid_value"; empty means Kind.Code()
    Message string   // English, safe to show to an authenticated admin
    Field   string   // optional, e.g. TOML dotted path "Services.web.Restart"
    Pos     *Pos     // optional position in a file
    Details []*Error // optional individual problems
    Cause   error    // logged / shown on the CLI, never sent over HTTP
}

func New(kind Kind, code, message string) *Error
func Newf(kind Kind, code, format string, args ...any) *Error
func Wrap(kind Kind, code string, cause error, message string) *Error
func (*Error) WithField(string) *Error
func (*Error) WithPos(Pos) *Error
func (*Error) EffectiveCode() string // Code, or Kind.Code() when empty
func Aggregate(kind Kind, code, message string, details []*Error) *Error // nil without details
func As(err error) (*Error, bool)
func From(err error, fallback Kind, code string) *Error
func Fprint(w io.Writer, err error)
func ExitCode(err error) int
```

`From` returns an existing `*Error` unchanged; otherwise it wraps `err` with the
fallback kind and code. The message is `err.Error()`, except for
`KindInternal`, where it is `internal error`.

Messages are lowercase without trailing punctuation. Messages must not contain
secrets such as password hashes. Anything that can reach an HTTP client must
not contain host file system paths; put them in `Cause`.

## Kinds

| Kind | HTTP status | Generic code | Exit code |
| --- | --- | --- | --- |
| `KindInternal` | 500 | `internal` | 1 |
| `KindInvalid` | 400 | `invalid` | 2 |
| `KindUnauthenticated` | 401 | `unauthenticated` | 1 |
| `KindForbidden` | 403 | `forbidden` | 1 |
| `KindNotFound` | 404 | `not_found` | 1 |
| `KindMethodNotAllowed` | 405 | `method_not_allowed` | 1 |
| `KindConflict` | 409 | `conflict` | 1 |
| `KindTooLarge` | 413 | `too_large` | 1 |
| `KindFailed` | 502 | `failed` (a service runtime or package failed) | 1 |
| `KindUnavailable` | 503 | `unavailable` | 1 |

## Rendering

| Sink | What is shown |
| --- | --- |
| HTTP (`netx.WriteErr`) | `success:false`, `message`, `code`, `field`, and `details` (`code`, `message`, `field`, `line`, `column`). Never `Pos.File` or `Cause`. `KindInternal` is always answered with the message `internal error`; the full error is logged |
| CLI (`Fprint`) | `error: <message>` (plus `: <cause>`), a location line when the error itself has `Pos`/`Field`, then one indented `file:line:col: field: message` line per detail, omitting missing parts. Plain errors print as `error: <err>` |
| Logs (`Error()`) | `file:line:col: field: message: cause`, followed by the details in parentheses |

## HTTP status mapping and envelope

`Kind.HTTPStatus` is the single mapping from kind to status (table above);
`netx.WriteErr` is its only HTTP consumer, and `KindForStatus` is the inverse
used when a status must be turned back into a kind. The envelope is
`{"success": false, "message", "code", "field"?, "details"?}`; there is no
`error` key and `code` is always present (`EffectiveCode`). Clients branch on
`code`, not `message`. Details carry `code`, `message` and optional `field`,
`line`, `column`; `Pos.File` and `Cause` never leave the process. Codes are
declared next to the package that raises them (`conf/errors.go`,
`service/spec/codes.go`, `web/management.go`, `admin`, `auth`); the
client-facing table is
[API errors](https://docs.arupa.dev/docs/arupa/v0/en/kernel/api-errors) and
must be updated when a code is added.
