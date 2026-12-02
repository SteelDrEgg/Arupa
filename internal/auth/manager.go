package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"arupa/internal/conf"
	"arupa/internal/errs"
)

// CookieName is the name of the session cookie.
const CookieName = "arupa-auth"

// neverExpiresCookieAge is the cookie lifetime used when SessionTTL is 0.
// Browsers cap cookie lifetime at about 400 days, so a longer value would be
// clamped anyway.
const neverExpiresCookieAge = 400 * 24 * time.Hour

// SessionStore holds active user sessions
type SessionStore struct {
	mu       sync.RWMutex
	sessions map[string]SessionData
}

// SessionData contains user session information. PasswordFingerprint is the
// hex sha256 of the user's stored password hash at login time; the hash itself
// is never kept.
type SessionData struct {
	Username            string
	CreatedAt           time.Time
	PasswordFingerprint string
}

// Global session store. Sessions live in memory only and are lost on restart.
var Sessions = &SessionStore{
	sessions: make(map[string]SessionData),
}

func passwordFingerprint(hash string) string {
	sum := sha256.Sum256([]byte(hash))
	return hex.EncodeToString(sum[:])
}

// current reports whether the session is still valid at now under the given
// TTL and the user's current configured password hash.
func (s SessionData) current(now time.Time, ttl time.Duration) bool {
	if ttl > 0 && now.After(s.CreatedAt.Add(ttl)) {
		return false
	}
	hash, ok := conf.GetUserPasswordHash(s.Username)
	return ok && passwordFingerprint(hash) == s.PasswordFingerprint
}

// GenerateToken creates a random token
func GenerateToken() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

// CreateSession creates a new session for the user and returns a token. It
// also sweeps sessions that have expired or whose user's password changed or
// was removed.
func CreateSession(username string) (string, error) {
	hash, ok := conf.GetUserPasswordHash(username)
	if !ok {
		return "", errs.New(errs.KindUnauthenticated, "auth.unknown_user", "unknown user")
	}
	token, err := GenerateToken()
	if err != nil {
		return "", err
	}

	now := time.Now()
	ttl := conf.GetSessionTTL()

	Sessions.mu.Lock()
	defer Sessions.mu.Unlock()

	for t, s := range Sessions.sessions {
		if !s.current(now, ttl) {
			delete(Sessions.sessions, t)
		}
	}
	Sessions.sessions[token] = SessionData{
		Username:            username,
		CreatedAt:           now,
		PasswordFingerprint: passwordFingerprint(hash),
	}
	return token, nil
}

// ValidateSession checks if a token is valid and returns the username.
// Sessions past SessionTTL, or whose user was deleted or changed password
// since login, are removed and rejected.
//
// Validation runs on every authenticated request, so the common path only
// takes the read lock; the write lock is taken only to remove a stale session.
func ValidateSession(token string) (string, bool) {
	Sessions.mu.RLock()
	session, exists := Sessions.sessions[token]
	Sessions.mu.RUnlock()
	if !exists {
		return "", false
	}
	if session.current(time.Now(), conf.GetSessionTTL()) {
		return session.Username, true
	}

	Sessions.mu.Lock()
	// Remove only the session we judged stale; the token is random, so a
	// replacement under the same key is not a practical concern, but compare
	// anyway to keep the removal exact.
	if stored, ok := Sessions.sessions[token]; ok && stored == session {
		delete(Sessions.sessions, token)
	}
	Sessions.mu.Unlock()
	return "", false
}

// DeleteSession removes a session (logout)
func DeleteSession(token string) {
	Sessions.mu.Lock()
	defer Sessions.mu.Unlock()
	delete(Sessions.sessions, token)
}

// SetCookie sets an HTTP cookie with the session token. The cookie lifetime
// is SessionTTL, or 400 days (the browser maximum) when sessions never expire.
func SetCookie(w http.ResponseWriter, token string) {
	age := conf.GetSessionTTL()
	if age <= 0 {
		age = neverExpiresCookieAge
	}
	cookie := &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   false, // Set to true in production with HTTPS
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(age / time.Second),
		Expires:  time.Now().Add(age),
	}
	http.SetCookie(w, cookie)
}

// ClearCookie removes the session cookie
func ClearCookie(w http.ResponseWriter) {
	cookie := &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Expires:  time.Unix(0, 0), // Expired time
	}
	http.SetCookie(w, cookie)
}

func tokenFromAuthorization(value string) (string, bool) {
	if value == "" {
		return "", false
	}
	// Support both "Bearer token" and "token" formats
	if strings.HasPrefix(value, "Bearer ") && len(value) > len("Bearer ") {
		return value[len("Bearer "):], true
	}
	return value, true
}

// tokenFromHeaders applies the single token lookup order: the session cookie
// first, and only when it is absent the Authorization header.
func tokenFromHeaders(h http.Header) (string, bool) {
	if c, err := (&http.Request{Header: h}).Cookie(CookieName); err == nil {
		return c.Value, true
	}
	return tokenFromAuthorization(h.Get("Authorization"))
}

// TokenFromRequest returns the session token carried by r, using the same
// lookup order as authentication: cookie first, then Authorization header.
func TokenFromRequest(r *http.Request) (string, bool) {
	return tokenFromHeaders(r.Header)
}

// IsAuthenticated checks if the request has a valid session (cookie or header)
func IsAuthenticated(r *http.Request) (string, bool) {
	user := UserFromRequest(r)
	return user.Username, user.Authenticated
}

// AuthenticateRequest validates the session token carried by r and resolves
// the user's configured groups.
func AuthenticateRequest(r *http.Request) User {
	token, ok := tokenFromHeaders(r.Header)
	if !ok {
		return User{}
	}

	username, valid := ValidateSession(token)
	if !valid {
		return User{}
	}
	return UserForUsername(username)
}
