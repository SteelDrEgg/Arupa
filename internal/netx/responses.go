package netx

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"arupa/internal/errs"
)

// APIResponse represents a successful API response.
type APIResponse struct {
	Success bool        `json:"success"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

// AuthResponse represents a successful authentication-related response.
type AuthResponse struct {
	Success  bool   `json:"success"`
	Message  string `json:"message"`
	Username string `json:"username,omitempty"`
	Token    string `json:"token,omitempty"`
}

// ErrorResponse is the HTTP error envelope. It never carries file positions'
// file names or underlying causes.
type ErrorResponse struct {
	Success bool          `json:"success"`
	Message string        `json:"message"`
	Code    string        `json:"code"`
	Field   string        `json:"field,omitempty"`
	Details []ErrorDetail `json:"details,omitempty"`
}

// ErrorDetail is one individual problem inside an ErrorResponse.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
}

// WriteJSON writes a JSON response with the specified status code
func WriteJSON(w http.ResponseWriter, statusCode int, data interface{}) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	return json.NewEncoder(w).Encode(data)
}

// WriteSuccess writes a successful JSON response
func WriteSuccess(w http.ResponseWriter, message string, data interface{}) error {
	return WriteJSON(w, http.StatusOK, APIResponse{
		Success: true,
		Message: message,
		Data:    data,
	})
}

// WriteErr writes err as the error envelope. Errors that are not *errs.Error
// use the fallback kind. Internal errors are logged in full and answered with
// a generic message.
func WriteErr(w http.ResponseWriter, err error, fallback errs.Kind) error {
	e := errs.From(err, fallback, "")
	response := ErrorResponse{
		Success: false,
		Message: e.Message,
		Code:    e.EffectiveCode(),
		Field:   e.Field,
	}
	if e.Kind == errs.KindInternal {
		logInternal(err)
		response = ErrorResponse{Success: false, Message: "internal error", Code: e.EffectiveCode()}
	} else {
		for _, d := range e.Details {
			response.Details = append(response.Details, errorDetail(d))
		}
		// A single positioned error (e.g. a TOML syntax error) carries its
		// line and column in one detail entry; the file path is never sent.
		if len(e.Details) == 0 && e.Pos != nil && (e.Pos.Line > 0 || e.Pos.Column > 0) {
			response.Details = []ErrorDetail{errorDetail(e)}
		}
	}
	return WriteJSON(w, e.Kind.HTTPStatus(), response)
}

func errorDetail(d *errs.Error) ErrorDetail {
	detail := ErrorDetail{Code: d.EffectiveCode(), Message: d.Message, Field: d.Field}
	if d.Pos != nil {
		detail.Line, detail.Column = d.Pos.Line, d.Pos.Column
	}
	return detail
}

func logInternal(err error) {
	slog.Default().Error("internal error", "component", "kernel", "from", "http", "err", err)
}

// writeKind writes a curated message with the generic code of kind.
func writeKind(w http.ResponseWriter, kind errs.Kind, message string) error {
	return WriteJSON(w, kind.HTTPStatus(), ErrorResponse{Success: false, Message: message, Code: kind.Code()})
}

// WriteError writes an error response for an arbitrary status. err is logged
// for server errors and never sent to the client.
func WriteError(w http.ResponseWriter, statusCode int, message string, err error) error {
	if err != nil && statusCode >= http.StatusInternalServerError {
		logInternal(err)
	}
	return WriteJSON(w, statusCode, ErrorResponse{
		Success: false,
		Message: message,
		Code:    errs.KindForStatus(statusCode).Code(),
	})
}

// WriteAuthSuccess writes a successful authentication response
func WriteAuthSuccess(w http.ResponseWriter, message string, username string) error {
	return WriteAuthSuccessWithToken(w, message, username, "")
}

// WriteAuthSuccessWithToken writes a successful authentication response with token
func WriteAuthSuccessWithToken(w http.ResponseWriter, message string, username string, token string) error {
	return WriteJSON(w, http.StatusOK, AuthResponse{
		Success:  true,
		Message:  message,
		Username: username,
		Token:    token,
	})
}

// WriteMethodNotAllowed writes a method not allowed response
func WriteMethodNotAllowed(w http.ResponseWriter) error {
	return writeKind(w, errs.KindMethodNotAllowed, "Method not allowed")
}

// WriteNotFound writes a not-found response.
func WriteNotFound(w http.ResponseWriter) error {
	return writeKind(w, errs.KindNotFound, "Not found")
}

// WriteBadRequest writes a bad request response
func WriteBadRequest(w http.ResponseWriter, message string) error {
	return writeKind(w, errs.KindInvalid, message)
}

// WritePayloadTooLarge writes a payload-too-large response.
func WritePayloadTooLarge(w http.ResponseWriter, message string) error {
	return writeKind(w, errs.KindTooLarge, message)
}
