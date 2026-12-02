package route

import (
	"net/http"
	"sort"
	"strings"

	"arupa/internal/access"
	"arupa/internal/auth"
	"arupa/internal/netx"
	"arupa/internal/service/httprewrite"
	"arupa/internal/service/spec"
	"arupa/internal/service/transport"
)

// ServeHTTP dispatches a request that did not match a host route to the
// longest matching service route.
func (r *Registry) ServeHTTP(w http.ResponseWriter, request *http.Request) {
	current, matchedPattern, allowed := r.matchHTTP(request.Method, request.URL.Path)
	if current == nil {
		if matchedPattern {
			writeMethodNotAllowed(w, allowed)
			return
		}
		if page, ok := r.errorPage(http.StatusNotFound); ok &&
			netx.WantsHTMLPage(request) && !netx.RequestPathMatches(request, page) {
			http.Redirect(w, request, page, http.StatusSeeOther)
			return
		}
		_ = netx.WriteNotFound(w)
		return
	}
	r.serveBinding(current, w, request)
}

func (r *Registry) matchHTTP(method, path string) (*binding, bool, []string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	best := ""
	for key, current := range r.http {
		rootMode := netx.RootPathExact
		if current.transport.Spec().Type == spec.TransportProxy ||
			current.transport.Spec().Type == spec.TransportStatic && current.transport.StaticDirectory() {
			rootMode = netx.RootPathSubtree
		}
		if netx.MatchPathPattern(path, key.pattern, rootMode) && len(key.pattern) > len(best) {
			best = key.pattern
		}
	}
	if best == "" {
		return nil, false, nil
	}
	method = normalizeMethod(method)
	allowedSet := make(map[string]struct{})
	var wildcard *binding
	for key, current := range r.http {
		if key.pattern != best {
			continue
		}
		if key.method == method {
			return current, true, nil
		}
		if key.method == "" {
			wildcard = current
		} else {
			allowedSet[key.method] = struct{}{}
		}
	}
	if wildcard != nil {
		return wildcard, true, nil
	}
	return nil, true, sortedMethods(allowedSet)
}

func (r *Registry) serveBinding(current *binding, w http.ResponseWriter, request *http.Request) {
	user := auth.UserFromRequest(request)
	endpoint := current.transport.Endpoint()
	if endpoint != nil && r.writeAccessError(w, request, endpoint.AccessPolicy().Check(user)) {
		return
	}
	if r.writeAccessError(w, request, current.route.HTTP.Access.Check(user)) {
		return
	}

	info := transport.RouteInfo{ID: current.route.ID, Pattern: current.route.HTTP.Pattern}
	handler := httprewrite.Handler(
		info.Pattern,
		current.route.HTTP.Rewrite,
		http.HandlerFunc(func(w http.ResponseWriter, downstream *http.Request) {
			current.transport.Serve(w, downstream, info)
		}),
	)
	handler.ServeHTTP(w, request)
}

func (r *Registry) writeAccessError(w http.ResponseWriter, request *http.Request, decision access.AccessDecision) bool {
	if decision == access.AccessAuthenticationRequired {
		if page, ok := r.errorPage(http.StatusUnauthorized); ok &&
			netx.WantsHTMLPage(request) && !netx.RequestPathMatches(request, page) {
			http.Redirect(w, request, page, http.StatusSeeOther)
			return true
		}
	}
	return auth.WriteAccessError(w, decision)
}

func normalizeMethod(method string) string {
	return strings.ToUpper(strings.TrimSpace(method))
}

func methodsConflict(a, b string) bool {
	return a == b || a == "" || b == ""
}

func formatMethod(method string) string {
	if method == "" {
		return "ANY"
	}
	return method
}

func sortedMethods(methods map[string]struct{}) []string {
	out := make([]string, 0, len(methods))
	for method := range methods {
		out = append(out, method)
	}
	sort.Strings(out)
	return out
}

func writeMethodNotAllowed(w http.ResponseWriter, allowed []string) {
	if len(allowed) > 0 {
		w.Header().Set("Allow", strings.Join(allowed, ", "))
	}
	_ = netx.WriteMethodNotAllowed(w)
}
