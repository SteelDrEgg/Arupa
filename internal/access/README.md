# internal/access

`access` holds the pure value types for host-verified identity and access
policy. It is a leaf package (standard library only) so that packages such as
`service/spec` can use these types without importing `auth` or `conf`.

## API

- `User{Username, Groups, Authenticated}` and `User.HasAnyGroup(groups)`: the
  identity attached to a request. An unauthenticated request has
  `Authenticated=false`.
- `AccessPolicy{RequireAuth, Groups}` (JSON and YAML tags `require_auth`,
  `groups`): an empty policy is public, `RequireAuth` permits any authenticated
  user, and a non-empty `Groups` requires membership in at least one group.
- `AccessPolicy.Check(user) AccessDecision` returning `AccessAllowed`,
  `AccessAuthenticationRequired` or `AccessForbidden`.

`internal/auth` re-exports these as type aliases and constants, so existing
callers keep compiling. `auth.UserForUsername`, which reads group membership
from `conf`, stays in `auth`.
