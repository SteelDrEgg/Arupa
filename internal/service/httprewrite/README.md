# arupa/internal/service/httprewrite

Route-relative HTTP rewriting shared by every HTTP transport: stripping the
matched route prefix from the request, forwarding it in
`X-Forwarded-Prefix`, and re-adding it to root-relative `Location` response
headers.

## Responsibilities

- Wrap a handler so the route prefix is removed from `URL.Path` (`Handler`)
  and recorded in the request context.
- Set `X-Forwarded-Prefix` for transports that need it
  (`SetForwardedPrefix`).
- Rewrite `Location` headers (`RewriteResponseHeaders`, `RewriteLocation`,
  `ResponseWriter` for non-streaming handlers).

## Not responsible for

- Route matching, access checks and transport selection (`route`).
- Deciding which headers a transport forwards beyond the prefix header.

## Key types and entry points

- `ForwardedPrefixHeader = "X-Forwarded-Prefix"`.
- `PrefixEnabled(*spec.RewriteRule)`, `LocationEnabled(*spec.RewriteRule)`.
- `Handler(pattern, rule, next) http.Handler`.
- `SetForwardedPrefix(headers, request)`.
- `RewriteResponseHeaders(headers, request)`, `RewriteLocation(location,
  prefix)`, `ResponseWriter(w, request)`.

## Dependencies

Imports: `internal/service/spec`.

Imported by: `route`, `transport`.

## Behavior and invariants

- `Handler` returns `next` unchanged when prefix rewriting is off or the
  pattern is `/` (empty prefix after trimming the trailing slash). It must
  run after matching and access checks, which use the external path.
- The prefix is the pattern without its trailing `/`. If stripping leaves an
  empty path, the path becomes `/`. Query, Host and other headers are
  untouched.
- `SetForwardedPrefix` always deletes any caller-supplied header first, so the
  value is kernel-owned; it is set only when a rewrite is active.
- `RewriteLocation` prepends the prefix only to root-relative locations
  (starting with `/` but not `//`) that parse as relative; relative,
  scheme-relative, absolute and invalid values are returned unchanged. Raw and
  escaped paths are both kept consistent.
- `Location` rewriting happens only when `Location` is enabled. The
  `ResponseWriter` wrapper rewrites headers once, at the first
  `WriteHeader`/`Write`; do not use it for streaming handlers (the proxy
  rewrites in `ModifyResponse` instead).
- `location` without `prefix` is rejected by `route`, not here.

## Rewrite internals

- `prefix` and `location` are plain booleans in `spec.RewriteRule`, false by
  default. Example: with `prefix` on, `/app/users?q=1` on pattern `/app/` is
  dispatched as `/users?q=1`.
- HTTP RPC and proxy transports receive the kernel-owned `X-Forwarded-Prefix`;
  static serving just sees the stripped path. The root pattern `/` has no
  removable prefix, so both rules are no-ops there.
- User-facing contract:
  [routing](https://docs.arupa.dev/docs/arupa/v0/en/service/routing).

## Related

- [../route/README.md](../route/README.md), [../transport/README.md](../transport/README.md),
  [../spec/README.md](../spec/README.md)
- [../README.md](../README.md)
  (HTTP routing)
