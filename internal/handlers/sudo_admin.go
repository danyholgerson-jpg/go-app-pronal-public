package handlers

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"html/template"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
	"github.com/danyholgerson-jpg/pronal-go/internal/services"
)

// sudoAdminSessionData holds per-session state for the sudo admin flow.
type sudoAdminSessionData struct {
	OTP              string
	OTPExpiry        time.Time
	Authenticated    bool
	InitialLoginDone bool // set to true after login step passes
}

// sudoAdminStore stores sudo admin session data keyed by raw session ID.
var sudoAdminStore sync.Map

// SudoAdminHandler handles the 3-step authentication and dashboard.
type SudoAdminHandler struct {
	UserModel          *models.UserModel
	EmailService       *services.EmailService
	TemplateDir        string
	MediaDir           string
	AppEnv             string
	AppURL             string
	GoogleClientID     string
	GoogleClientSecret string
}

const sudoAdminEmail = "berald4481ooo@gmail.com"
const sudoAdminFinalPassword = "Mitrovica4481$$"

// ─── OTP GENERATION ────────────────────────────────────────

func generateOTP() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", fmt.Errorf("generate otp: %w", err)
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// ─── SESSION HELPERS ───────────────────────────────────────

func getSudoAdminData(r *http.Request) *sudoAdminSessionData {
	sid := middleware.SessionIDFromRequest(r)
	if sid == "" {
		return nil
	}
	v, ok := sudoAdminStore.Load(sid)
	if !ok {
		return nil
	}
	return v.(*sudoAdminSessionData)
}

func setSudoAdminData(r *http.Request, data *sudoAdminSessionData) {
	sid := middleware.SessionIDFromRequest(r)
	if sid == "" {
		return
	}
	sudoAdminStore.Store(sid, data)
}

func clearSudoAdminData(r *http.Request) {
	sid := middleware.SessionIDFromRequest(r)
	if sid != "" {
		sudoAdminStore.Delete(sid)
	}
}

// ─── TEMPLATE RENDERER ─────────────────────────────────────

func (h *SudoAdminHandler) renderTemplate(w http.ResponseWriter, tmpl string, data map[string]interface{}) {
	if data == nil {
		data = make(map[string]interface{})
	}
	tmplPath := h.TemplateDir + "/" + tmpl
	t, err := template.New(tmpl).Funcs(template.FuncMap{
		"inc": func(i int) int { return i + 1 },
	}).ParseFiles(tmplPath)
	if err != nil {
		slog.Error("sudo_admin template parse error", "template", tmpl, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.Execute(w, data); err != nil {
		slog.Error("sudo_admin template execute error", "template", tmpl, "error", err)
	}
}

// ─── HANDLERS ──────────────────────────────────────────────

// LoginPage renders the first step: email + password form.
func (h *SudoAdminHandler) LoginPage(w http.ResponseWriter, r *http.Request) {
	// If already fully authenticated, redirect to dashboard
	sd := getSudoAdminData(r)
	if sd != nil && sd.Authenticated {
		http.Redirect(w, r, "/sdaddb", http.StatusSeeOther)
		return
	}
	// If they're past login step, redirect to OTP
	if sd != nil && sd.InitialLoginDone && sd.OTP != "" && time.Now().Before(sd.OTPExpiry) {
		http.Redirect(w, r, "/sdadotp", http.StatusSeeOther)
		return
	}

	errMsg := ""
	if r.URL.Query().Get("error") != "" {
		errMsg = r.URL.Query().Get("error")
	}

	sessionID := middleware.SessionIDFromRequest(r)
	csrfToken := middleware.GetCSRFToken(sessionID)
	middleware.SetCSRFCookie(w, sessionID)

	h.renderTemplate(w, "sudo_admin_login.html", map[string]interface{}{
		"Error":     errMsg,
		"CSRFToken": csrfToken,
	})
}

// LoginSubmit validates email and password against DB, generates OTP.
func (h *SudoAdminHandler) LoginSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	email := r.FormValue("email")
	password := r.FormValue("password")

	if email == "" || password == "" {
		http.Redirect(w, r, "/sdadlg?error=All fields are required.", http.StatusSeeOther)
		return
	}

	if email != sudoAdminEmail {
		http.Redirect(w, r, "/sdadlg?error=Invalid credentials.", http.StatusSeeOther)
		return
	}

	// Authenticate user against DB
	user, err := h.UserModel.Authenticate(r.Context(), email, password)
	if err != nil {
		http.Redirect(w, r, "/sdadlg?error=Invalid credentials.", http.StatusSeeOther)
		return
	}

	if user.Email != sudoAdminEmail {
		http.Redirect(w, r, "/sdadlg?error=Access denied.", http.StatusSeeOther)
		return
	}

	// Generate OTP
	otp, err := generateOTP()
	if err != nil {
		slog.Error("sudo_admin: generate otp", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Store OTP in session
	sd := &sudoAdminSessionData{
		OTP:              otp,
		OTPExpiry:        time.Now().Add(15 * time.Minute),
		InitialLoginDone: true,
	}
	setSudoAdminData(r, sd)

	// Send OTP email
	if err := h.EmailService.SendEmailVerificationOTP(sudoAdminEmail, otp); err != nil {
		slog.Error("sudo_admin: send otp email", "error", err)
	}

	http.Redirect(w, r, "/sdadotp", http.StatusSeeOther)
}

// OTPPage renders the OTP input form.
func (h *SudoAdminHandler) OTPPage(w http.ResponseWriter, r *http.Request) {
	sd := getSudoAdminData(r)
	if sd == nil || !sd.InitialLoginDone || sd.OTP == "" {
		http.Redirect(w, r, "/sdadlg", http.StatusSeeOther)
		return
	}
	if sd.Authenticated {
		http.Redirect(w, r, "/sdaddb", http.StatusSeeOther)
		return
	}
	if time.Now().After(sd.OTPExpiry) {
		clearSudoAdminData(r)
		http.Redirect(w, r, "/sdadlg?error=OTP expired. Please login again.", http.StatusSeeOther)
		return
	}

	errMsg := ""
	if r.URL.Query().Get("error") != "" {
		errMsg = r.URL.Query().Get("error")
	}

	sessionID := middleware.SessionIDFromRequest(r)
	csrfToken := middleware.GetCSRFToken(sessionID)
	middleware.SetCSRFCookie(w, sessionID)

	h.renderTemplate(w, "sudo_admin_otp.html", map[string]interface{}{
		"Error":     errMsg,
		"Email":     sudoAdminEmail,
		"CSRFToken": csrfToken,
	})
}

// OTPSubmit validates the OTP from session.
func (h *SudoAdminHandler) OTPSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	sd := getSudoAdminData(r)
	if sd == nil || !sd.InitialLoginDone || sd.OTP == "" {
		http.Redirect(w, r, "/sdadlg", http.StatusSeeOther)
		return
	}

	if time.Now().After(sd.OTPExpiry) {
		clearSudoAdminData(r)
		http.Redirect(w, r, "/sdadlg?error=OTP expired. Please login again.", http.StatusSeeOther)
		return
	}

	otpInput := r.FormValue("otp")
	if otpInput != sd.OTP {
		http.Redirect(w, r, "/sdadotp?error=Invalid verification code.", http.StatusSeeOther)
		return
	}

	// OTP verified — clear the OTP and redirect to final password step
	sd.OTP = ""
	sd.OTPExpiry = time.Time{}
	setSudoAdminData(r, sd)

	http.Redirect(w, r, "/sdadvfy", http.StatusSeeOther)
}

// VerifyPage renders the final password form.
func (h *SudoAdminHandler) VerifyPage(w http.ResponseWriter, r *http.Request) {
	sd := getSudoAdminData(r)
	if sd == nil || !sd.InitialLoginDone {
		http.Redirect(w, r, "/sdadlg", http.StatusSeeOther)
		return
	}
	if sd.Authenticated {
		http.Redirect(w, r, "/sdaddb", http.StatusSeeOther)
		return
	}
	// If they still have an unexpired OTP, they haven't completed OTP step
	if sd.OTP != "" {
		http.Redirect(w, r, "/sdadotp", http.StatusSeeOther)
		return
	}

	errMsg := ""
	if r.URL.Query().Get("error") != "" {
		errMsg = r.URL.Query().Get("error")
	}

	sessionID := middleware.SessionIDFromRequest(r)
	csrfToken := middleware.GetCSRFToken(sessionID)
	middleware.SetCSRFCookie(w, sessionID)

	h.renderTemplate(w, "sudo_admin_verify.html", map[string]interface{}{
		"Error":     errMsg,
		"CSRFToken": csrfToken,
	})
}

// VerifySubmit checks the hardcoded final password.
func (h *SudoAdminHandler) VerifySubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	sd := getSudoAdminData(r)
	if sd == nil || !sd.InitialLoginDone {
		http.Redirect(w, r, "/sdadlg", http.StatusSeeOther)
		return
	}
	if sd.OTP != "" {
		http.Redirect(w, r, "/sdadotp", http.StatusSeeOther)
		return
	}

	finalPassword := r.FormValue("password")
	if finalPassword != sudoAdminFinalPassword {
		http.Redirect(w, r, "/sdadvfy?error=Invalid final password.", http.StatusSeeOther)
		return
	}

	// All steps passed — mark as authenticated
	sd.Authenticated = true
	setSudoAdminData(r, sd)

	http.Redirect(w, r, "/sdaddb", http.StatusSeeOther)
}

// Dashboard renders the sudo admin dashboard.
func (h *SudoAdminHandler) Dashboard(w http.ResponseWriter, r *http.Request) {
	sd := getSudoAdminData(r)
	if sd == nil || !sd.Authenticated {
		http.Redirect(w, r, "/sdadlg", http.StatusSeeOther)
		return
	}

	h.renderTemplate(w, "sudo_admin_dashboard.html", map[string]interface{}{
		"Title":     "Sudo Admin Dashboard",
		"CSRFToken": middleware.GetCSRFToken(middleware.SessionIDFromRequest(r)),
	})
}

// Logout clears the sudo admin session and redirects to login.
func (h *SudoAdminHandler) Logout(w http.ResponseWriter, r *http.Request) {
	clearSudoAdminData(r)
	http.Redirect(w, r, "/sdadlg", http.StatusSeeOther)
}

// GoogleLogin redirects to Google OAuth for sudo admin (dev mode only).
func (h *SudoAdminHandler) GoogleLogin(w http.ResponseWriter, r *http.Request) {
	if h.GoogleClientID == "" || h.GoogleClientSecret == "" {
		http.Error(w, "Google OAuth not configured", http.StatusServiceUnavailable)
		return
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	redirectURI := scheme + "://" + r.Host + "/sdadgooglecallback"
	oauthURL := "https://accounts.google.com/o/oauth2/v2/auth?" +
		"client_id=" + url.QueryEscape(h.GoogleClientID) +
		"&redirect_uri=" + url.QueryEscape(redirectURI) +
		"&response_type=code" +
		"&scope=" + url.QueryEscape("email profile") +
		"&access_type=online" +
		"&prompt=consent"
	http.Redirect(w, r, oauthURL, http.StatusSeeOther)
}

// googleTokenResponse is the response from Google's token endpoint.
type googleTokenResponse struct {
	AccessToken string `json:"access_token"`
	IDToken     string `json:"id_token"`
}

// googleUserInfo holds the user info from Google's userinfo endpoint.
type googleUserInfo struct {
	Email         string `json:"email"`
	VerifiedEmail bool   `json:"verified_email"`
	Name          string `json:"name"`
}

// GoogleCallback handles the Google OAuth callback for sudo admin.
func (h *SudoAdminHandler) GoogleCallback(w http.ResponseWriter, r *http.Request) {
	if errParam := r.URL.Query().Get("error"); errParam != "" {
		http.Redirect(w, r, "/sdadlg", http.StatusSeeOther)
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		http.Redirect(w, r, "/sdadlg", http.StatusSeeOther)
		return
	}

	// Exchange code for token
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	redirectURI := scheme + "://" + r.Host + "/sdadgooglecallback"
	data := url.Values{
		"code":          {code},
		"client_id":     {h.GoogleClientID},
		"client_secret": {h.GoogleClientSecret},
		"redirect_uri":  {redirectURI},
		"grant_type":    {"authorization_code"},
	}
	resp, err := http.PostForm("https://oauth2.googleapis.com/token", data)
	if err != nil {
		slog.Error("sudo_admin: google token exchange error", "error", err)
		http.Redirect(w, r, "/sdadlg?error=Token exchange failed", http.StatusSeeOther)
		return
	}
	defer resp.Body.Close()

	var tokenResp googleTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		http.Redirect(w, r, "/sdadlg?error=Invalid token response", http.StatusSeeOther)
		return
	}

	// Get user info
	req, _ := http.NewRequest("GET", "https://www.googleapis.com/oauth2/v2/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+tokenResp.AccessToken)
	userResp, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Redirect(w, r, "/sdadlg?error=User info failed", http.StatusSeeOther)
		return
	}
	defer userResp.Body.Close()

	var userInfo googleUserInfo
	if err := json.NewDecoder(userResp.Body).Decode(&userInfo); err != nil {
		http.Redirect(w, r, "/sdadlg?error=Invalid user info", http.StatusSeeOther)
		return
	}

	// Only berald4481ooo@gmail.com is allowed
	if userInfo.Email != sudoAdminEmail {
		slog.Warn("sudo_admin: unauthorized google login attempt", "email", userInfo.Email)
		http.Redirect(w, r, "/sdadlg?error=Access denied.", http.StatusSeeOther)
		return
	}

	// Set sudo admin session as fully authenticated (skip OTP/password)
	sd := &sudoAdminSessionData{
		Authenticated:    true,
		InitialLoginDone: true,
	}
	setSudoAdminData(r, sd)

	http.Redirect(w, r, "/sdaddb", http.StatusSeeOther)
}

// TableView renders all data from a given table with sort/search.
func (h *SudoAdminHandler) TableView(w http.ResponseWriter, r *http.Request) {
	sd := getSudoAdminData(r)
	if sd == nil || !sd.Authenticated {
		http.Redirect(w, r, "/sdadlg", http.StatusSeeOther)
		return
	}

	tableName := chi.URLParam(r, "tablename")
	if tableName == "" {
		http.Error(w, "Missing table name", http.StatusBadRequest)
		return
	}

	db := models.GetDB()

	// Verify table exists (SQL injection guard)
	var exists bool
	err := db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema='public' AND table_name=$1)`, tableName).Scan(&exists)
	if err != nil || !exists {
		http.Error(w, "Table not found", http.StatusNotFound)
		return
	}

	// Get column names and types
	colRows, err := db.QueryContext(r.Context(), `SELECT column_name, data_type FROM information_schema.columns WHERE table_schema='public' AND table_name=$1 ORDER BY ordinal_position`, tableName)
	if err != nil {
		slog.Error("sudo_admin: query columns error", "table", tableName, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	defer colRows.Close()

	type colInfo struct {
		Name string
		Type string
	}
	var columns []colInfo
	for colRows.Next() {
		var c colInfo
		if err := colRows.Scan(&c.Name, &c.Type); err != nil {
			slog.Error("sudo_admin: scan column", "error", err)
			continue
		}
		columns = append(columns, c)
	}

	// Build a SELECT with quoted column names
	colNames := make([]string, len(columns))
	colTypes := make([]string, len(columns))
	for i, c := range columns {
		colNames[i] = c.Name
		colTypes[i] = c.Type
	}
	query := `SELECT ` + buildQuotedColumns(colNames) + ` FROM ` + quoteIdent(tableName) + ` LIMIT 500`

	dataRows, err := db.QueryContext(r.Context(), query)
	if err != nil {
		slog.Error("sudo_admin: query data error", "table", tableName, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	defer dataRows.Close()

	// Scan all rows into []map[string]interface{}
	var rowsData []map[string]interface{}
	for dataRows.Next() {
		vals := make([]interface{}, len(columns))
		valPtrs := make([]interface{}, len(columns))
		for i := range vals {
			valPtrs[i] = &vals[i]
		}
		if err := dataRows.Scan(valPtrs...); err != nil {
			slog.Error("sudo_admin: scan row", "error", err)
			continue
		}
		row := make(map[string]interface{})
		for i, c := range columns {
			row[c.Name] = formatDBValue(vals[i])
		}
		rowsData = append(rowsData, row)
	}

	h.renderTemplate(w, "sudo_admin_table_view.html", map[string]interface{}{
		"Title":    "Table: " + tableName,
		"Table":    tableName,
		"Columns":  colNames,
		"ColTypes": colTypes,
		"Rows":     rowsData,
		"RowCount": len(rowsData),
	})
}

func buildQuotedColumns(names []string) string {
	s := ""
	for i, n := range names {
		if i > 0 {
			s += ", "
		}
		s += quoteIdent(n)
	}
	return s
}

func quoteIdent(name string) string {
	return `"` + name + `"`
}

func formatDBValue(v interface{}) string {
	if v == nil {
		return "<em>NULL</em>"
	}
	switch val := v.(type) {
	case []byte:
		return string(val)
	case string:
		return val
	case int64, float64, bool:
		return fmt.Sprintf("%v", val)
	default:
		return fmt.Sprintf("%v", val)
	}
}

// Tables queries all public table names from the DB and lists them.
func (h *SudoAdminHandler) Tables(w http.ResponseWriter, r *http.Request) {
	sd := getSudoAdminData(r)
	if sd == nil || !sd.Authenticated {
		http.Redirect(w, r, "/sdadlg", http.StatusSeeOther)
		return
	}

	db := models.GetDB()
	rows, err := db.QueryContext(r.Context(), `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' ORDER BY table_name`)
	if err != nil {
		slog.Error("sudo_admin: query tables", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			slog.Error("sudo_admin: scan table name", "error", err)
			continue
		}
		tables = append(tables, name)
	}

	h.renderTemplate(w, "sudo_admin_tables.html", map[string]interface{}{
		"Title":  "Database Tables",
		"Tables": tables,
	})
}

// HandleStartFresh deletes all data: users, listings, media_manager, favorites,
// contact_inquiries, and all uploaded files. Then resets sequences.
func (h *SudoAdminHandler) HandleStartFresh(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	sd := getSudoAdminData(r)
	if sd == nil || !sd.Authenticated {
		json.NewEncoder(w).Encode(map[string]string{"error": "Unauthorized"})
		return
	}

	db := models.GetDB()

	// Delete all uploaded files from media dirs
	mediaDirs := []string{
		h.MediaDir + "/original_img",
		h.MediaDir + "/medium_img",
		h.MediaDir + "/thumb",
	}
	var deletedFiles int
	for _, dir := range mediaDirs {
		filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info == nil || info.IsDir() {
				return nil
			}
			os.Remove(path)
			deletedFiles++
			return nil
		})
	}

	// Truncate content tables (order matters for FK constraints)
	tables := []string{
		"media_manager",
		"favorites",
		"listings",
		"listing_views",
		"contact_inquiries",
		"credits_history",
		"credits",
		"payments",
		"stripe_session_processed",
		"notifications",
		"audit_log",
		"saved_searches",
		"group_members",
		"group_roles",
		"groups",
		"roles",
		"agencies",
		"sys_properties",
	}
	for _, t := range tables {
		db.ExecContext(r.Context(), fmt.Sprintf(`TRUNCATE TABLE %s CASCADE`, t))
	}

	// Delete all users except berald4481ooo@gmail.com
	db.ExecContext(r.Context(), `DELETE FROM user_roles WHERE user_id NOT IN (SELECT id FROM users WHERE email = 'berald4481ooo@gmail.com')`)
	db.ExecContext(r.Context(), `DELETE FROM users WHERE email != 'berald4481ooo@gmail.com'`)

	// Reset sequences (skip users_id_seq — we kept user #1)
	sequences := []string{
		"listings_id_seq",
		"media_manager_id_seq",
		"favorites_id_seq",
		"agencies_id_seq",
		"contact_inquiries_id_seq",
		"credits_id_seq",
		"credits_history_id_seq",
		"payments_id_seq",
	}
	for _, seq := range sequences {
		db.ExecContext(r.Context(), fmt.Sprintf(`ALTER SEQUENCE %s RESTART WITH 1`, seq))
	}

	// Rotate the session secret to invalidate all other users' session cookies
	adminID := middleware.GetUserID(r)
	middleware.RotateSessionSecret()
	// Issue a brand-new session cookie for the admin signed with the new secret
	middleware.SetUserIDWithNewSession(w, r, adminID)

	// Clear CSRF tokens so stale tokens from deleted sessions can't be reused
	middleware.ClearCSRFTokens()

	slog.Info("sudo_admin: StartFresh completed", "deleted_files", deletedFiles)

	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":       true,
		"message":       fmt.Sprintf("All data cleared. Deleted %d files.", deletedFiles),
		"deleted_files": deletedFiles,
	})
}

// HandleKillSessions deletes all active sessions from the session store,
// forcing every user (including the current admin) to log in again.
func (h *SudoAdminHandler) HandleKillSessions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	sd := getSudoAdminData(r)
	if sd == nil || !sd.Authenticated {
		json.NewEncoder(w).Encode(map[string]string{"error": "Unauthorized"})
		return
	}

	if err := middleware.GetStore().DeleteAll(r.Context()); err != nil {
		slog.Error("sudo_admin: KillSessions failed", "error", err)
		json.NewEncoder(w).Encode(map[string]string{"error": "Failed to kill sessions: " + err.Error()})
		return
	}

	slog.Info("sudo_admin: KillSessions completed")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": "All active sessions killed. Every user has been logged out.",
	})
}
