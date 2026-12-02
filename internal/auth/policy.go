package auth

import (
	"arupa/internal/access"
	"arupa/internal/conf"
)

// The value types live in package access; these aliases keep existing callers
// compiling.
type (
	User           = access.User
	AccessPolicy   = access.AccessPolicy
	AccessDecision = access.AccessDecision
)

const (
	AccessAllowed                = access.AccessAllowed
	AccessAuthenticationRequired = access.AccessAuthenticationRequired
	AccessForbidden              = access.AccessForbidden
)

// UserForUsername builds the host-verified user object from configured group
// membership. Group names and membership are copied so callers cannot mutate
// global configuration through a request object.
func UserForUsername(username string) User {
	if username == "" {
		return User{}
	}

	return User{
		Username:      username,
		Groups:        conf.GetGroupsForUser(username),
		Authenticated: true,
	}
}
