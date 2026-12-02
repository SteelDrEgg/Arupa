# internal/auth

Authentication for the kernel: login sessions, password verification, and the
HTTP and Socket.IO middleware that turn a request into a `User` and enforce
route access.

## Owns

- The in-memory session store and session cookie (`manager.go`).
- Password hashing and verification for configured users (`user.go`).
- Middleware: `WithUser`, `RequireAuth`, `RouteAccess`, Socket.IO handshake
  authentication, and `WriteAccessError` (`middleware.go`).
- Resolving a username to a `User` with its configured groups (`policy.go`).

## Does not own

- The `User`, `AccessPolicy` and `AccessDecision` types: they live in
  `internal/access`; auth re-exports them as aliases.
- User, group and `SessionTTL` configuration: `internal/conf`.
- Login/logout HTTP endpoints: `internal/web`.
- The error envelope and status mapping: `internal/errs` and `internal/netx`.

## Session lifecycle

A session records the username, creation time, and a fingerprint (hex sha256)
of the user's stored password hash at login. The hash itself is never stored
or logged.

`ValidateSession` rejects, and deletes, a session when:

- the token is unknown;
- `SessionTTL > 0` and now is past creation time plus TTL. The TTL is read at
  validation time, so a config reload applies to existing sessions;
- the user no longer exists, or the current password-hash fingerprint differs
  from the one recorded at login.

So changing a password (API, `arupa -user`, manual edit plus reload) or
deleting a user revokes that user's sessions. Group changes need no
revocation: groups are resolved on every request.

`SessionTTL == 0` means sessions never expire. Unset means 24h.

`CreateSession` fails for an unknown user and opportunistically sweeps all
sessions that are expired or no longer match their user. There is no
background goroutine.

Cookie `arupa-auth` (HttpOnly, SameSite=Lax, path `/`) has Max-Age and Expires
equal to `SessionTTL`. When the TTL is 0 it uses 400 days, the lifetime cap
browsers apply.

## Token extraction

One helper serves HTTP requests and the Socket.IO handshake: the `arupa-auth`
cookie is used if present (even if empty); only without the cookie is the
`Authorization` header used. `Bearer <token>` yields the token; any other
value is taken as the token itself.

## Timing

`VerifyPassword` for an unknown user still runs a bcrypt comparison against a
lazily generated dummy hash, so timing does not reveal whether a user exists.

## Errors

Rendered through `netx.WriteErr`:

| Code | Kind | HTTP |
| --- | --- | --- |
| `auth.unauthenticated` | unauthenticated | 401 |
| `auth.forbidden` | forbidden | 403 |
| `auth.hash_failed` | internal | 500 (from `NewUser`) |
| `auth.unknown_user` | unauthenticated | 401 (from `CreateSession`) |

HTML browser requests rejected as unauthenticated by `RequireAuth` are
redirected (303) to the configured 401 page instead, when one is set and the
request is not already for it.

## Global state

`Sessions`, the in-memory session store, guarded by a mutex. Sessions are lost
when the kernel restarts. The dummy bcrypt hash is generated once per process.
