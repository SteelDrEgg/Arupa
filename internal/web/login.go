package web

import (
	"net/http"

	"arupa/internal/auth"
	"arupa/internal/errs"
	"arupa/internal/netx"
)

// LoginRequest represents the login request payload
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

var (
	errMethodNotAllowed = errs.New(errs.KindMethodNotAllowed, "", "method not allowed")
	errInvalidLogin     = errs.New(errs.KindUnauthenticated, CodeInvalidCredential, "invalid username or password")
	errNotAuthenticated = errs.New(errs.KindUnauthenticated, CodeUnauthenticated, "not authenticated")
)

// StartLogin registers all login-related routes with the given mux
// TODO: api location better be dynamic
func StartLogin(mux *http.ServeMux) {
	// API endpoints
	mux.HandleFunc("/api/login", handleLogin)
	mux.HandleFunc("/api/logout", handleLogout)
	mux.HandleFunc("/api/check-auth", handleCheckAuth)
}

// handleLogin processes login requests
func handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		fail(w, errMethodNotAllowed)
		return
	}

	limitBody(w, r)
	var loginReq LoginRequest
	if !decodeBody(w, r, &loginReq, false) {
		return
	}

	if !auth.VerifyPassword(loginReq.Username, loginReq.Password) {
		fail(w, errInvalidLogin)
		return
	}

	token, err := auth.CreateSession(loginReq.Username)
	if err != nil {
		fail(w, err)
		return
	}

	auth.SetCookie(w, token)

	// Return both cookie (for browser) and token (for frontend token-based auth)
	_ = netx.WriteAuthSuccessWithToken(w, "Login successful", loginReq.Username, token)
}

// handleLogout processes logout requests
func handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		fail(w, errMethodNotAllowed)
		return
	}

	if token, exists := auth.TokenFromRequest(r); exists {
		auth.DeleteSession(token)
	}
	auth.ClearCookie(w)

	_ = netx.WriteAuthSuccess(w, "Logout successful", "")
}

// handleCheckAuth checks if the user is authenticated
func handleCheckAuth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		fail(w, errMethodNotAllowed)
		return
	}

	username, authenticated := auth.IsAuthenticated(r)
	if !authenticated {
		fail(w, errNotAuthenticated)
		return
	}

	_ = netx.WriteAuthSuccess(w, "Authenticated", username)
}
