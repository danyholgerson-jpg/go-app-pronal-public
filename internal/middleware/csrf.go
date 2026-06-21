package middleware

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// csrfEntry holds a CSRF token and its expiry.
type csrfEntry struct {
	Token     string
	ExpiresAt time.Time
}

// csrfStore is an in-memory store of CSRF tokens keyed by session ID.
var csrfStore sync.Map

const (
	csrfTokenLen   = 32 // bytes → 64 hex chars
	csrfMaxAge     = 2 * time.Hour
	csrfCookieName = "pronal-csrf-token"
)

// GenerateToken creates a new CSRF token, stores it, and returns it.
func GenerateToken(sessionID string) string {
	b := make([]byte, csrfTokenLen)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	token := hex.EncodeToString(b)

	csrfStore.Store(sessionID, &csrfEntry{
		Token:     token,
		ExpiresAt: time.Now().Add(csrfMaxAge),
	})
	return token
}

// ValidateToken checks if a CSRF token is valid for the given session.
func ValidateToken(sessionID, token string) bool {
	if sessionID == "" || token == "" {
		return false
	}
	v, ok := csrfStore.Load(sessionID)
	if !ok {
		return false
	}
	entry, ok := v.(*csrfEntry)
	if !ok {
		return false
	}
	if time.Now().After(entry.ExpiresAt) {
		csrfStore.Delete(sessionID)
		return false
	}
	// Constant-time comparison
	if subtle.ConstantTimeCompare([]byte(entry.Token), []byte(token)) != 1 {
		return false
	}
	return true
}

// CSRFMiddleware protects mutating requests (POST, PUT, DELETE, PATCH)
// by requiring a valid CSRF token header or form field.
//
// The token must be sent as X-CSRF-Token header or _csrf form field.
func CSRFMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only check mutating methods
		if r.Method == "GET" || r.Method == "HEAD" || r.Method == "OPTIONS" {
			next.ServeHTTP(w, r)
			return
		}

		sessionID := SessionIDFromRequest(r)
		if sessionID == "" {
			http.Error(w, "No session", http.StatusForbidden)
			return
		}

		// Extract token from header or form
		token := r.Header.Get("X-CSRF-Token")
		if token == "" {
			token = r.FormValue("_csrf")
		}

		if !ValidateToken(sessionID, token) {
			http.Error(w, fmt.Sprintf("Invalid or missing CSRF token"), http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// SetCSRFCookie writes the CSRF token cookie on GET responses so the frontend
// can read it and include it in subsequent requests.
// Uses the existing valid token if one exists; generates a new one only if absent.
func SetCSRFCookie(w http.ResponseWriter, sessionID string) {
	token := GetCSRFToken(sessionID)
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(csrfMaxAge.Seconds()),
	})
}

// GetCSRFToken returns the current CSRF token for a session (generates one if absent).
func GetCSRFToken(sessionID string) string {
	v, ok := csrfStore.Load(sessionID)
	if ok {
		if entry, ok := v.(*csrfEntry); ok && time.Now().Before(entry.ExpiresAt) {
			return entry.Token
		}
	}
	return GenerateToken(sessionID)
}

// CleanupExpiredCSRFTokens periodically removes expired tokens.
// Call this in a goroutine on startup: go CleanupExpiredCSRFTokens(10 * time.Minute)
func CleanupExpiredCSRFTokens(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		now := time.Now()
		csrfStore.Range(func(key, value interface{}) bool {
			if entry, ok := value.(*csrfEntry); ok && now.After(entry.ExpiresAt) {
				csrfStore.Delete(key)
			}
			return true
		})
	}
}

// ClearCSRFTokens removes all CSRF tokens from the store.
func ClearCSRFTokens() {
	csrfStore.Range(func(key, _ interface{}) bool {
		csrfStore.Delete(key)
		return true
	})
}

// CSRFMiddlewareWithCookie is a convenience wrapper that also sets the CSRF cookie
// on GET requests. Use this as your main CSRF middleware.
func CSRFMiddlewareWithCookie(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Skip CSRF for payment webhooks (signature verified internally), audit-images endpoint,
		// and sudo-admin POST endpoints (already protected via getSudoAdminData + sudo session auth)
		if r.URL.Path == "/payments/nexapay/webhook" || r.URL.Path == "/payments/payram/webhook" ||
			r.URL.Path == "/api/audit-images" ||
			r.URL.Path == "/sdadstartfresh" || r.URL.Path == "/sdadkillsessions" {
			next.ServeHTTP(w, r)
			return
		}
		sessionID := SessionIDFromRequest(r)
		if sessionID != "" && (r.Method == "GET" || r.Method == "HEAD" || r.Method == "OPTIONS") {
			SetCSRFCookie(w, sessionID)
		}
		CSRFMiddleware(next).ServeHTTP(w, r)
	})
}
