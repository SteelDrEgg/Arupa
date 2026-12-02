package auth

import (
	"context"
	"net/http"

	"arupa/internal/conf"
	"arupa/internal/errs"
	"arupa/internal/netx"

	"github.com/zishang520/socket.io/servers/socket/v3"
)

type userContextKey struct{}

var (
	errUnauthenticated = errs.New(errs.KindUnauthenticated, "auth.unauthenticated", "authentication required")
	errForbidden       = errs.New(errs.KindForbidden, "auth.forbidden", "access forbidden")
)

// WithUser authenticates each HTTP request once and stores the result in its
// context for host and service handlers to reuse.
func WithUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := AuthenticateRequest(r)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userContextKey{}, user)))
	})
}

// UserFromRequest returns the request's cached identity, authenticating lazily
// when the request did not pass through WithUser.
func UserFromRequest(r *http.Request) User {
	if user, ok := r.Context().Value(userContextKey{}).(User); ok {
		return user
	}
	return AuthenticateRequest(r)
}

// RequireAuth is a middleware that checks authentication for protected routes
func RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !UserFromRequest(r).Authenticated {
			if page, ok := conf.GetPagePath(http.StatusUnauthorized); ok && netx.WantsHTMLPage(r) && !netx.RequestPathMatches(r, page) {
				http.Redirect(w, r, page, http.StatusSeeOther)
				return
			}
			_ = netx.WriteErr(w, errUnauthenticated, errs.KindUnauthenticated)
			return
		}
		next(w, r)
	}
}

// RouteAccess applies the current top-level configured route group rules
// before the request reaches host or service routing. The longest matching
// pattern wins. Rules are read per request so configuration reloads take
// effect without rebuilding the HTTP server.
func RouteAccess(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		allow := conf.GetRouteAllow()
		_, groups, ok := matchRouteAccess(r.Method, r.URL.Path, allow)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}

		decision := (AccessPolicy{Groups: groups}).Check(UserFromRequest(r))
		if WriteAccessError(w, decision) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

func matchRouteAccess(method, path string, allow map[string][]string) (string, []string, bool) {
	best := ""
	bestPathLength := -1
	bestMethodRank := -1
	var groups []string
	for key, candidateGroups := range allow {
		pattern, err := netx.ParseMethodPathPattern(key)
		if err != nil || !netx.MatchMethodPathPattern(method, path, pattern, netx.RootPathExact) {
			continue
		}
		pathLength := len(pattern.Path)
		methodRank := netx.MethodMatchRank(method, pattern.Method)
		if pathLength < bestPathLength ||
			(pathLength == bestPathLength && methodRank <= bestMethodRank) {
			continue
		}
		best = key
		bestPathLength = pathLength
		bestMethodRank = methodRank
		groups = candidateGroups
	}
	return best, groups, best != ""
}

// WriteAccessError writes the HTTP response corresponding to an access
// decision and reports whether the request was rejected.
func WriteAccessError(w http.ResponseWriter, decision AccessDecision) bool {
	switch decision {
	case AccessAuthenticationRequired:
		_ = netx.WriteErr(w, errUnauthenticated, errs.KindUnauthenticated)
		return true
	case AccessForbidden:
		_ = netx.WriteErr(w, errForbidden, errs.KindForbidden)
		return true
	default:
		return false
	}
}

// AuthenticateSocketIO validates the session token carried by the Socket.IO
// handshake and resolves the current user's groups.
func AuthenticateSocketIO(client *socket.Socket) (User, bool) {
	if client == nil || client.Handshake() == nil {
		return User{}, false
	}

	headers := http.Header{}
	for key, raw := range client.Handshake().Headers {
		switch values := raw.(type) {
		case []string:
			for _, v := range values {
				headers.Add(key, v)
			}
		case string:
			headers.Add(key, values)
		}
	}
	token, ok := tokenFromHeaders(headers)
	if !ok {
		return User{}, false
	}
	username, valid := ValidateSession(token)
	if !valid {
		return User{}, false
	}
	return UserForUsername(username), true
}

func UserFromSocket(client *socket.Socket) User {
	user, _ := AuthenticateSocketIO(client)
	return user
}
