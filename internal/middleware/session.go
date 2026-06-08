package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// sessionEntry holds the data for an active session.
type sessionEntry struct {
	UserID    int
	Lang      string
	CreatedAt time.Time
}

// Session middleware configuration.
const (
	sessionCookieName = "pronal-session"
	sessionMaxAge     = 24 * time.Hour * 7 // 7 days
	sessionKeyLen     = 32                 // bytes → 64 hex chars
)

var sessionSecret []byte

// InitSession initialises the session middleware with a secret key and session store.
// Called once at startup with the appropriate store (memory or Redis).
func InitSession(secret string, store SessionStore) {
	sessionSecret = []byte(secret)
	if len(sessionSecret) == 0 {
		sessionSecret = []byte("pronal-default-secret-change-me")
	}
	if store == nil {
		store = NewMemorySessionStore()
	}
	SetStore(store)
}

// generateSessionID creates a cryptographically random session ID and signs it.
func generateSessionID() (string, error) {
	b := make([]byte, sessionKeyLen)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("session: generate id: %w", err)
	}
	raw := hex.EncodeToString(b)
	return signSessionID(raw), nil
}

// signSessionID creates an HMAC-signed session ID: raw.sig.
func signSessionID(raw string) string {
	mac := hmac.New(sha256.New, sessionSecret)
	mac.Write([]byte(raw))
	sig := hex.EncodeToString(mac.Sum(nil))
	return raw + "." + sig
}

// verifySessionID checks the HMAC signature of a session ID.
func verifySessionID(signed string) (string, bool) {
	parts := strings.SplitN(signed, ".", 2)
	if len(parts) != 2 {
		return "", false
	}
	raw, sig := parts[0], parts[1]
	mac := hmac.New(sha256.New, sessionSecret)
	mac.Write([]byte(raw))
	expected := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		return "", false
	}
	return raw, true
}

// getSessionID extracts and verifies the session ID from the request cookie.
func getSessionID(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return "", false
	}
	raw, ok := verifySessionID(cookie.Value)
	if !ok {
		return "", false
	}
	return raw, true
}

// setSessionCookie writes the session cookie on the response.
func setSessionCookie(w http.ResponseWriter, signedID string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    signedID,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionMaxAge.Seconds()),
	})
}

// clearSessionCookie expires the session cookie.
func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// SessionMiddleware is an HTTP middleware that attaches session handling.
// It ensures a session exists for every request (creating one if absent).
func SessionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawID, ok := getSessionID(r)
		if !ok {
			// Create a new session
			signedID, err := generateSessionID()
			if err != nil {
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			rawID, _ = verifySessionID(signedID)
			setSessionCookie(w, signedID)
			currentStore.Set(r.Context(), rawID, &sessionEntry{
				UserID:    0,
				Lang:      "sq",
				CreatedAt: time.Now(),
			}, sessionMaxAge)
		} else {
			// Refresh cookie expiry
			if cookie, err := r.Cookie(sessionCookieName); err == nil {
				setSessionCookie(w, cookie.Value)
			}
			// Ensure entry exists
			if existing, _ := currentStore.Get(r.Context(), rawID); existing == nil {
				currentStore.Set(r.Context(), rawID, &sessionEntry{
					UserID:    0,
					Lang:      "sq",
					CreatedAt: time.Now(),
				}, sessionMaxAge)
			}
		}
		// Store rawID in context for helpers
		ctx := context.WithValue(r.Context(), sessionCtxKey, rawID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// GetUserID returns the authenticated user ID from the session, or 0 if not logged in.
func GetUserID(r *http.Request) int {
	rawID := getSessionIDFromContext(r)
	if rawID == "" {
		return 0
	}
	entry, err := currentStore.Get(r.Context(), rawID)
	if err != nil || entry == nil {
		return 0
	}
	return entry.UserID
}

// SetUserID stores the user ID in the session.
func SetUserID(w http.ResponseWriter, r *http.Request, id int) {
	rawID := getSessionIDFromContext(r)
	if rawID == "" {
		// Create a new session
		signedID, err := generateSessionID()
		if err != nil {
			return
		}
		rawID, _ = verifySessionID(signedID)
		setSessionCookie(w, signedID)
	}
	entry := &sessionEntry{
		UserID:    id,
		Lang:      "sq",
		CreatedAt: time.Now(),
	}
	currentStore.Set(r.Context(), rawID, entry, sessionMaxAge)
}

// SetUserIDWithNewSession creates a brand-new session with the given user ID,
// generates a new signed cookie, stores it in Redis, and sets the cookie on the
// response. Unlike SetUserID, this always issues a fresh session ID regardless
// of any existing session in the request context. Use when the session secret
// has been rotated (e.g. HandleStartFresh).
func SetUserIDWithNewSession(w http.ResponseWriter, r *http.Request, userID int) {
	signedID, err := generateSessionID()
	if err != nil {
		slog.Error("session: SetUserIDWithNewSession generate error", "error", err)
		return
	}
	rawID, _ := verifySessionID(signedID)
	setSessionCookie(w, signedID)
	entry := &sessionEntry{
		UserID:    userID,
		Lang:      "sq",
		CreatedAt: time.Now(),
	}
	currentStore.Set(r.Context(), rawID, entry, sessionMaxAge)
}

// GetLang returns the language stored in the session (defaults to "sq").
func GetLang(r *http.Request) string {
	rawID := getSessionIDFromContext(r)
	if rawID == "" {
		return "sq"
	}
	entry, err := currentStore.Get(r.Context(), rawID)
	if err != nil || entry == nil || entry.Lang == "" {
		return "sq"
	}
	return entry.Lang
}

// SetLang stores the language in the session.
func SetLang(w http.ResponseWriter, r *http.Request, lang string) {
	rawID := getSessionIDFromContext(r)
	if rawID == "" {
		signedID, err := generateSessionID()
		if err != nil {
			return
		}
		rawID, _ = verifySessionID(signedID)
		setSessionCookie(w, signedID)
	}
	entry, _ := currentStore.Get(r.Context(), rawID)
	if entry == nil {
		entry = &sessionEntry{}
	}
	entry.Lang = lang
	entry.CreatedAt = time.Now()
	currentStore.Set(r.Context(), rawID, entry, sessionMaxAge)
}

// IsAuthenticated returns true if the current session has a logged-in user.
func IsAuthenticated(r *http.Request) bool {
	return GetUserID(r) > 0
}

// ClearSession removes the session data and expires the cookie.
func ClearSession(w http.ResponseWriter, r *http.Request) {
	rawID := getSessionIDFromContext(r)
	if rawID != "" {
		currentStore.Delete(r.Context(), rawID)
	}
	clearSessionCookie(w)
}

// SessionIDFromRequest extracts the raw session ID from a request for direct use.
func SessionIDFromRequest(r *http.Request) string {
	return getSessionIDFromContext(r)
}

// CleanupExpiredSessions periodically removes expired session entries.
// Call this in a goroutine on startup: go CleanupExpiredSessions(10 * time.Minute)
func CleanupExpiredSessions(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		currentStore.CleanupExpired(context.Background(), sessionMaxAge)
	}
}

// -- context helpers --

type contextKeyType string

const sessionCtxKey contextKeyType = "session_id"

func getSessionIDFromContext(r *http.Request) string {
	if v := r.Context().Value(sessionCtxKey); v != nil {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// GetUserIDStr returns the user ID as a string (useful for template contexts).
func GetUserIDStr(r *http.Request) string {
	id := GetUserID(r)
	if id == 0 {
		return ""
	}
	return strconv.Itoa(id)
}
