package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"arupa/internal/admin"
	"arupa/internal/auth"
	"arupa/internal/conf"
	"arupa/internal/errs"
	"arupa/internal/netx"
)

// Error codes emitted by this package.
const (
	CodeInvalidJSON       = "request.invalid_json"
	CodeTooLarge          = "request.too_large"
	CodeInvalidQuery      = "request.invalid_query"
	CodeAPINotFound       = "api.not_found"
	CodeInvalidCredential = "auth.invalid_credentials"
	CodeUnauthenticated   = "auth.unauthenticated"
)

// maxBodyBytes is the largest request body accepted by management endpoints
// and login.
const maxBodyBytes = 1 << 20

// ReservedHTTP returns the HTTP patterns owned by the kernel. A trailing "/"
// reserves the whole subtree, so services cannot register anything under
// /api/ or /socket.io/.
func ReservedHTTP() []string {
	return []string{"/socket.io/", "/api/"}
}

// StartAPIFallback answers every /api/ request that no more specific kernel
// route matched with a JSON 404. This includes wrong methods on kernel paths.
func StartAPIFallback(mux *http.ServeMux) {
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		_ = netx.WriteErr(w, errs.New(errs.KindNotFound, CodeAPINotFound, "api endpoint not found"), errs.KindNotFound)
	})
}

type optionalField[T any] struct {
	Present bool
	Null    bool
	Value   T
}

func (field *optionalField[T]) UnmarshalJSON(data []byte) error {
	field.Present = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		field.Null = true
		return nil
	}
	return json.Unmarshal(data, &field.Value)
}

// management wraps a handler of one API capability: authentication, the
// capability switch and the request body limit.
func management(capability conf.APICapability, next http.HandlerFunc) http.HandlerFunc {
	return auth.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
		if !conf.APIEnabled(capability) {
			// A disabled capability answers exactly like a path that does
			// not exist, so clients cannot probe which capabilities are off.
			_ = netx.WriteErr(w, errs.New(errs.KindNotFound, CodeAPINotFound, "api endpoint not found"), errs.KindNotFound)
			return
		}
		limitBody(w, r)
		next(w, r)
	})
}

func limitBody(w http.ResponseWriter, r *http.Request) {
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	}
}

// decodeRequest decodes one JSON value into target, rejecting unknown fields.
// On failure it writes the error response and returns false.
func decodeRequest(w http.ResponseWriter, r *http.Request, target any) bool {
	return decodeBody(w, r, target, true)
}

func decodeBody(w http.ResponseWriter, r *http.Request, target any, strict bool) bool {
	decoder := json.NewDecoder(r.Body)
	if strict {
		decoder.DisallowUnknownFields()
	}
	if err := decoder.Decode(target); err != nil {
		_ = netx.WriteErr(w, bodyError(err, "request body is not valid json"), errs.KindInvalid)
		return false
	}
	if strict {
		if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
			_ = netx.WriteErr(w, bodyError(err, "request body must contain one json value"), errs.KindInvalid)
			return false
		}
	}
	return true
}

func bodyError(err error, message string) *errs.Error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return errs.Wrap(errs.KindTooLarge, CodeTooLarge, err, "request body is too large")
	}
	return errs.Wrap(errs.KindInvalid, CodeInvalidJSON, err, message)
}

// fail writes err as the error envelope; errors that are not *errs.Error are
// internal.
func fail(w http.ResponseWriter, err error) {
	_ = netx.WriteErr(w, err, errs.KindInternal)
}

func (field optionalField[T]) optional() admin.Optional[T] {
	return admin.Optional[T]{Present: field.Present, Null: field.Null, Value: field.Value}
}
