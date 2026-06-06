package handlers

import (
	"crypto/rand"
	"fmt"
	"html/template"
	"log"
	"math/big"
	"net/http"
	"sync"
	"time"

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
	UserModel    *models.UserModel
	EmailService *services.EmailService
	TemplateDir  string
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
	t, err := template.ParseFiles(tmplPath)
	if err != nil {
		log.Printf("sudo_admin template parse error (%s): %v", tmpl, err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.Execute(w, data); err != nil {
		log.Printf("sudo_admin template execute error (%s): %v", tmpl, err)
	}
}

// ─── HANDLERS ──────────────────────────────────────────────

// LoginPage renders the first step: email + password form.
func (h *SudoAdminHandler) LoginPage(w http.ResponseWriter, r *http.Request) {
	// If already fully authenticated, redirect to dashboard
	sd := getSudoAdminData(r)
	if sd != nil && sd.Authenticated {
		http.Redirect(w, r, "/sudo-admin/dashboard", http.StatusSeeOther)
		return
	}
	// If they're past login step, redirect to OTP
	if sd != nil && sd.InitialLoginDone && sd.OTP != "" && time.Now().Before(sd.OTPExpiry) {
		http.Redirect(w, r, "/sudo-admin/otp", http.StatusSeeOther)
		return
	}

	errMsg := ""
	if r.URL.Query().Get("error") != "" {
		errMsg = r.URL.Query().Get("error")
	}

	h.renderTemplate(w, "sudo_admin_login.html", map[string]interface{}{
		"Error": errMsg,
		"Email": sudoAdminEmail,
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
		http.Redirect(w, r, "/sudo-admin/login?error=All fields are required.", http.StatusSeeOther)
		return
	}

	if email != sudoAdminEmail {
		http.Redirect(w, r, "/sudo-admin/login?error=Invalid credentials.", http.StatusSeeOther)
		return
	}

	// Authenticate user against DB
	user, err := h.UserModel.Authenticate(email, password)
	if err != nil {
		http.Redirect(w, r, "/sudo-admin/login?error=Invalid credentials.", http.StatusSeeOther)
		return
	}

	if user.Email != sudoAdminEmail {
		http.Redirect(w, r, "/sudo-admin/login?error=Access denied.", http.StatusSeeOther)
		return
	}

	// Generate OTP
	otp, err := generateOTP()
	if err != nil {
		log.Printf("sudo_admin: generate otp: %v", err)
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
		log.Printf("sudo_admin: send otp email: %v", err)
	}

	http.Redirect(w, r, "/sudo-admin/otp", http.StatusSeeOther)
}

// OTPPage renders the OTP input form.
func (h *SudoAdminHandler) OTPPage(w http.ResponseWriter, r *http.Request) {
	sd := getSudoAdminData(r)
	if sd == nil || !sd.InitialLoginDone || sd.OTP == "" {
		http.Redirect(w, r, "/sudo-admin/login", http.StatusSeeOther)
		return
	}
	if sd.Authenticated {
		http.Redirect(w, r, "/sudo-admin/dashboard", http.StatusSeeOther)
		return
	}
	if time.Now().After(sd.OTPExpiry) {
		clearSudoAdminData(r)
		http.Redirect(w, r, "/sudo-admin/login?error=OTP expired. Please login again.", http.StatusSeeOther)
		return
	}

	errMsg := ""
	if r.URL.Query().Get("error") != "" {
		errMsg = r.URL.Query().Get("error")
	}

	h.renderTemplate(w, "sudo_admin_otp.html", map[string]interface{}{
		"Error": errMsg,
		"Email": sudoAdminEmail,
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
		http.Redirect(w, r, "/sudo-admin/login", http.StatusSeeOther)
		return
	}

	if time.Now().After(sd.OTPExpiry) {
		clearSudoAdminData(r)
		http.Redirect(w, r, "/sudo-admin/login?error=OTP expired. Please login again.", http.StatusSeeOther)
		return
	}

	otpInput := r.FormValue("otp")
	if otpInput != sd.OTP {
		http.Redirect(w, r, "/sudo-admin/otp?error=Invalid verification code.", http.StatusSeeOther)
		return
	}

	// OTP verified — clear the OTP and redirect to final password step
	sd.OTP = ""
	sd.OTPExpiry = time.Time{}
	setSudoAdminData(r, sd)

	http.Redirect(w, r, "/sudo-admin/verify", http.StatusSeeOther)
}

// VerifyPage renders the final password form.
func (h *SudoAdminHandler) VerifyPage(w http.ResponseWriter, r *http.Request) {
	sd := getSudoAdminData(r)
	if sd == nil || !sd.InitialLoginDone {
		http.Redirect(w, r, "/sudo-admin/login", http.StatusSeeOther)
		return
	}
	if sd.Authenticated {
		http.Redirect(w, r, "/sudo-admin/dashboard", http.StatusSeeOther)
		return
	}
	// If they still have an unexpired OTP, they haven't completed OTP step
	if sd.OTP != "" {
		http.Redirect(w, r, "/sudo-admin/otp", http.StatusSeeOther)
		return
	}

	errMsg := ""
	if r.URL.Query().Get("error") != "" {
		errMsg = r.URL.Query().Get("error")
	}

	h.renderTemplate(w, "sudo_admin_verify.html", map[string]interface{}{
		"Error": errMsg,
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
		http.Redirect(w, r, "/sudo-admin/login", http.StatusSeeOther)
		return
	}
	if sd.OTP != "" {
		http.Redirect(w, r, "/sudo-admin/otp", http.StatusSeeOther)
		return
	}

	finalPassword := r.FormValue("password")
	if finalPassword != sudoAdminFinalPassword {
		http.Redirect(w, r, "/sudo-admin/verify?error=Invalid final password.", http.StatusSeeOther)
		return
	}

	// All steps passed — mark as authenticated
	sd.Authenticated = true
	setSudoAdminData(r, sd)

	http.Redirect(w, r, "/sudo-admin/dashboard", http.StatusSeeOther)
}

// Dashboard renders the sudo admin dashboard.
func (h *SudoAdminHandler) Dashboard(w http.ResponseWriter, r *http.Request) {
	sd := getSudoAdminData(r)
	if sd == nil || !sd.Authenticated {
		http.Redirect(w, r, "/sudo-admin/login", http.StatusSeeOther)
		return
	}

	h.renderTemplate(w, "sudo_admin_dashboard.html", map[string]interface{}{
		"Title": "Sudo Admin Dashboard",
	})
}

// Logout clears the sudo admin session and redirects to login.
func (h *SudoAdminHandler) Logout(w http.ResponseWriter, r *http.Request) {
	clearSudoAdminData(r)
	http.Redirect(w, r, "/sudo-admin/login", http.StatusSeeOther)
}
