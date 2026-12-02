package transport

import (
	"io"
	"net/http"
	"os"
	"path/filepath"

	"arupa/internal/auth"
	"arupa/internal/netx"
	"arupa/internal/service/httprewrite"
	"arupa/internal/service/spec"
)

// MaxRequestBody bounds the request body forwarded to an HTTP RPC transport.
const MaxRequestBody = 8 << 20

// RouteInfo identifies the route that matched a request. HTTP RPC transports
// report it to the service.
type RouteInfo struct {
	ID      string
	Pattern string
}

// Serve answers one request on the transport. Access checks and prefix
// rewriting are the caller's concern; every transport type is served through
// this single entry.
func (b *Binding) Serve(w http.ResponseWriter, request *http.Request, route RouteInfo) {
	switch b.spec.Type {
	case spec.TransportHTTP:
		b.serveRPC(w, request, route)
	case spec.TransportStatic:
		b.serveStatic(w, request)
	case spec.TransportProxy:
		b.handler.ServeHTTP(w, request)
	default:
		_ = netx.WriteError(w, http.StatusBadGateway, "invalid route transport", nil)
	}
}

func (b *Binding) serveStatic(w http.ResponseWriter, request *http.Request) {
	w = httprewrite.ResponseWriter(w, request)
	path := b.staticPath
	if b.staticDir {
		http.FileServer(http.Dir(path)).ServeHTTP(w, request)
		return
	}
	file, err := os.Open(path)
	if err != nil {
		http.NotFound(w, request)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		http.NotFound(w, request)
		return
	}
	http.ServeContent(w, request, filepath.Base(path), info.ModTime(), file)
}

func (b *Binding) serveRPC(w http.ResponseWriter, request *http.Request, route RouteInfo) {
	user := auth.UserFromRequest(request)
	body, err := io.ReadAll(io.LimitReader(request.Body, MaxRequestBody+1))
	if err != nil {
		_ = netx.WriteBadRequest(w, "failed to read request body")
		return
	}
	if len(body) > MaxRequestBody {
		_ = netx.WritePayloadTooLarge(w, "request body too large")
		return
	}
	headers := request.Header.Clone()
	httprewrite.SetForwardedPrefix(headers, request)
	InjectVerifiedIdentity(headers, user)
	ctx, cancel := b.endpoint.CallContext(request.Context())
	defer cancel()
	response, err := b.endpoint.Connection().HandleHTTP(ctx, &spec.HTTPRequest{
		RouteID: route.ID, RoutePattern: route.Pattern,
		Method: request.Method, Path: request.URL.Path, Query: request.URL.RawQuery,
		Headers: headers, Body: body, RemoteAddr: request.RemoteAddr,
		User: userOrNil(user),
	})
	if err != nil {
		_ = netx.WriteError(w, http.StatusBadGateway, "service handler failed", err)
		return
	}
	responseHeaders := response.Headers.Clone()
	httprewrite.RewriteResponseHeaders(responseHeaders, request)
	for name, values := range responseHeaders {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	status := response.Status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = w.Write(response.Body)
}

func userOrNil(user spec.User) *spec.User {
	if !user.Authenticated {
		return nil
	}
	return &user
}
