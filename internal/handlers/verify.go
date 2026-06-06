package handlers

import (
	"html/template"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
)

// VerifyHandler holds dependencies for email verification handlers.
type VerifyHandler struct {
	UserModel   *models.UserModel
	TemplateDir string
	AppURL      string
}

// VerifyEmail handles email verification via token in query string.
// GET /verify-email?token=xxx&user_id=NNN
func (h *VerifyHandler) VerifyEmail(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	userIDStr := r.URL.Query().Get("user_id")

	if token == "" || userIDStr == "" {
		h.renderError(w, r, "Invalid verification link. The token or user ID is missing.")
		return
	}

	var userID int
	if _, err := parseTokenInt(userIDStr); err != nil {
		h.renderError(w, r, "Invalid verification link. User ID is malformed.")
		return
	}
	userID = parseIntOrZero(userIDStr)

	// Find the user
	user, err := h.UserModel.FindByID(r.Context(), userID)
	if err != nil {
		slog.Error("verify: user lookup error", "error", err)
		h.renderError(w, r, "User not found. The verification link may be invalid.")
		return
	}

	if user.EmailVerified {
		h.renderSuccess(w, r, "Your email is already verified. You can close this page.")
		return
	}

	// Check token and expiry
	if user.EmailVerifyToken == nil || *user.EmailVerifyToken != token {
		h.renderError(w, r, "Invalid verification token. Please request a new verification email.")
		return
	}

	if user.EmailVerifyExpires == nil || time.Now().After(*user.EmailVerifyExpires) {
		h.renderError(w, r, "Verification link has expired. Please request a new verification email.")
		return
	}

	// Verify the email
	err = h.UserModel.SetEmailVerified(r.Context(), userID)
	if err != nil {
		slog.Error("verify: set verified error", "error", err)
		h.renderError(w, r, "An error occurred while verifying your email. Please try again.")
		return
	}

	// Clear the verification token
	_, err = h.UserModel.DB.Exec(
		`UPDATE users SET email_verify_token = NULL, email_verify_expires = NULL WHERE id = $1`,
		userID,
	)
	if err != nil {
		slog.Error("verify: clear token error", "error", err)
	}

	slog.Info("verify: email verified", "user_id", userID, "email", user.Email)
	h.renderSuccess(w, r, "Your email has been verified successfully! You can close this page.")
}

// renderSuccess renders a success page.
func (h *VerifyHandler) renderSuccess(w http.ResponseWriter, r *http.Request, message string) {
	data := map[string]interface{}{
		"Lang":            middleware.GetLang(r),
		"IsAuthenticated": middleware.IsAuthenticated(r),
		"UserID":          middleware.GetUserIDStr(r),
		"Success":         message,
	}
	h.renderTemplate(w, r, "verify_result.html", data)
}

// renderError renders an error page.
func (h *VerifyHandler) renderError(w http.ResponseWriter, r *http.Request, message string) {
	data := map[string]interface{}{
		"Lang":            middleware.GetLang(r),
		"IsAuthenticated": middleware.IsAuthenticated(r),
		"UserID":          middleware.GetUserIDStr(r),
		"Error":           message,
	}
	h.renderTemplate(w, r, "verify_result.html", data)
}

// renderTemplate is a helper to render an HTML template.
func (h *VerifyHandler) renderTemplate(w http.ResponseWriter, r *http.Request, tmpl string, data map[string]interface{}) {
	if data == nil {
		data = make(map[string]interface{})
	}
	if _, ok := data["Lang"]; !ok {
		data["Lang"] = middleware.GetLang(r)
	}
	if _, ok := data["IsAuthenticated"]; !ok {
		data["IsAuthenticated"] = middleware.IsAuthenticated(r)
	}
	if _, ok := data["UserID"]; !ok {
		data["UserID"] = middleware.GetUserIDStr(r)
	}
	if _, ok := data["CSRFToken"]; !ok {
		data["CSRFToken"] = middleware.GetCSRFToken(middleware.SessionIDFromRequest(r))
	}

	tmplPath := h.TemplateDir + "/" + tmpl
	t, err := template.ParseFiles(tmplPath)
	if err != nil {
		slog.Error("template parse error", "template", tmpl, "error", err)
		// Fallback: render a plain text response
		if msg, ok := data["Error"]; ok {
			http.Error(w, msg.(string), http.StatusBadRequest)
		} else if msg, ok := data["Success"]; ok {
			w.Write([]byte(msg.(string)))
		} else {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
		}
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.Execute(w, data); err != nil {
		slog.Error("template execute error", "template", tmpl, "error", err)
	}
}

// parseTokenInt validates an integer string without importing strconv.
func parseTokenInt(s string) (int, error) {
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, nil
		}
	}
	return 0, nil
}

// parseIntOrZero converts a string to int, returning 0 on failure.
func parseIntOrZero(s string) int {
	var n int
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}
