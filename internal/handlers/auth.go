package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
	"github.com/danyholgerson-jpg/pronal-go/internal/seo"
)

// AuthHandler holds dependencies for authentication handlers.
type AuthHandler struct {
	UserModel          *models.UserModel
	TemplateDir        string
	GoogleClientID     string
	GoogleClientSecret string
	AppURL             string
}

// LoginPage renders the login form.
func (h *AuthHandler) LoginPage(w http.ResponseWriter, r *http.Request) {
	if middleware.IsAuthenticated(r) {
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}
	h.renderTemplate(w, r, "login.html", map[string]interface{}{
		"GoogleClientID": h.GoogleClientID,
		"AppURL":         h.AppURL,
	})
}

// LoginSubmit handles login form submission.
func (h *AuthHandler) LoginSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	login := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	lang := middleware.GetLang(r)

	if login == "" || password == "" {
		h.renderTemplate(w, r, "login.html", map[string]interface{}{
			"Error":          getLocalised(lang, "auth", "fields_required", "All fields are required."),
			"GoogleClientID": h.GoogleClientID,
			"AppURL":         h.AppURL,
		})
		return
	}

	user, err := h.UserModel.Authenticate(r.Context(), login, password)
	if err != nil {
		errMsg := getLocalised(lang, "auth", "invalid_credentials", "Invalid username/email or password.")
		h.renderTemplate(w, r, "login.html", map[string]interface{}{
			"Error":          errMsg,
			"GoogleClientID": h.GoogleClientID,
			"AppURL":         h.AppURL,
		})
		return
	}

	middleware.SetUserID(w, r, user.ID)
	middleware.SetLang(w, r, user.Lang)

	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}

// RegisterPage renders the registration form.
func (h *AuthHandler) RegisterPage(w http.ResponseWriter, r *http.Request) {
	if middleware.IsAuthenticated(r) {
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}
	h.renderTemplate(w, r, "register.html", map[string]interface{}{
		"GoogleClientID": h.GoogleClientID,
		"AppURL":         h.AppURL,
		"FirstName":      "",
		"LastName":       "",
		"Email":          "",
		"PhonePrefix":    "+355",
		"PhoneNumber":    "",
		"Username":       "",
		"UserType":       "private",
		"Terms":          false,
		"Errors":         map[string]string{},
	})
}

// RegisterSubmit handles registration form submission.
func (h *AuthHandler) RegisterSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	lang := middleware.GetLang(r)
	firstName := strings.TrimSpace(r.FormValue("first_name"))
	lastName := strings.TrimSpace(r.FormValue("last_name"))
	email := strings.TrimSpace(strings.ToLower(r.FormValue("email")))
	phonePrefix := strings.TrimSpace(r.FormValue("phone_prefix"))
	phoneNumber := strings.TrimSpace(r.FormValue("phone_number"))
	username := strings.TrimSpace(r.FormValue("username"))
	userType := strings.TrimSpace(r.FormValue("user_type"))
	password := r.FormValue("password")
	passwordConfirm := r.FormValue("password_confirm")
	agreeTerms := r.FormValue("terms") == "on"

	errors := make(map[string]string)

	if firstName == "" {
		errors["first_name"] = getLocalised(lang, "auth", "required", "This field is required.")
	}
	if lastName == "" {
		errors["last_name"] = getLocalised(lang, "auth", "required", "This field is required.")
	}
	if email == "" {
		errors["email"] = getLocalised(lang, "auth", "required", "This field is required.")
	} else if !strings.Contains(email, "@") {
		errors["email"] = getLocalised(lang, "auth", "invalid_email", "Please enter a valid email address.")
	} else {
		unique, err := h.UserModel.CheckEmailUniqueness(r.Context(), email)
		if err != nil {
			slog.Error("email uniqueness check error", "error", err)
		} else if !unique {
			errors["email"] = getLocalised(lang, "auth", "email_taken", "This email is already registered.")
		}
	}
	if username == "" {
		errors["username"] = getLocalised(lang, "auth", "required", "This field is required.")
	} else {
		unique, err := h.UserModel.CheckUsernameUniqueness(r.Context(), username)
		if err != nil {
			slog.Error("username uniqueness check error", "error", err)
		} else if !unique {
			errors["username"] = getLocalised(lang, "auth", "username_taken", "This username is already taken.")
		}
	}
	if userType == "agent" && phoneNumber == "" {
		errors["phone_number"] = getLocalised(lang, "auth", "phone_required", "Phone number is required for agents.")
	}
	if userType == "" {
		userType = "private"
	}
	if password == "" {
		errors["password"] = getLocalised(lang, "auth", "required", "This field is required.")
	} else if len(password) < 8 {
		errors["password"] = getLocalised(lang, "auth", "password_min", "Password must be at least 8 characters.")
	}
	if password != passwordConfirm {
		errors["password_confirm"] = getLocalised(lang, "auth", "passwords_mismatch", "Passwords do not match.")
	}
	if !agreeTerms {
		errors["terms"] = getLocalised(lang, "auth", "terms_required", "You must agree to the terms and conditions.")
	}

	if len(errors) > 0 {
		h.renderTemplate(w, r, "register.html", map[string]interface{}{
			"Errors":         errors,
			"FirstName":      firstName,
			"LastName":       lastName,
			"Email":          email,
			"PhonePrefix":    phonePrefix,
			"PhoneNumber":    phoneNumber,
			"Username":       username,
			"UserType":       userType,
			"GoogleClientID": h.GoogleClientID,
			"AppURL":         h.AppURL,
		})
		return
	}

	hash, err := models.HashPassword(password)
	if err != nil {
		slog.Error("password hash error", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	mobilePhone := ""
	if phonePrefix != "" || phoneNumber != "" {
		mobilePhone = models.StripPhonePrefix(phonePrefix + phoneNumber)
	}

	user := &models.User{
		FirstName:    firstName,
		LastName:     lastName,
		Email:        email,
		MobilePhone:  mobilePhone,
		Username:     username,
		PasswordHash: hash,
		UserType:     userType,
		Lang:         lang,
	}

	userID, err := h.UserModel.Create(r.Context(), user)
	if err != nil {
		slog.Error("create user error", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	if crErr := h.grantInitialCredits(r.Context(), userID); crErr != nil {
		slog.Error("grant initial credits error", "error", crErr)
	}

	middleware.SetUserID(w, r, userID)
	middleware.SetLang(w, r, lang)

	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}

func (h *AuthHandler) grantInitialCredits(ctx context.Context, userID int) error {
	_, err := h.UserModel.DB.ExecContext(ctx,
		`INSERT INTO credits (user_id, credits) VALUES ($1, $2)
		 ON CONFLICT (user_id, agency_id) WHERE agency_id IS NULL
		 DO UPDATE SET credits = credits.credits + $2`,
		userID, 10,
	)
	if err != nil {
		_, err2 := h.UserModel.DB.ExecContext(ctx,
			`INSERT INTO credits (user_id, credits) VALUES ($1, $2)`,
			userID, 10,
		)
		if err2 != nil {
			return err2
		}
	}
	return nil
}

// ─── GOOGLE OAUTH ───────────────────────────────────────

// googleRedirectURI builds the OAuth callback URL from the configured AppURL.
// Using AppURL instead of r.Host ensures the port and scheme match exactly
// what's registered in Google Cloud Console, regardless of nginx proxy behavior.
func googleRedirectURI(baseURL string) string {
	baseURL = strings.TrimRight(baseURL, "/")
	return baseURL + "/auth/google/callback"
}

// GoogleLogin redirects the user to Google OAuth consent screen.
func (h *AuthHandler) GoogleLogin(w http.ResponseWriter, r *http.Request) {
	if h.GoogleClientID == "" || h.GoogleClientSecret == "" {
		slog.Warn("Google OAuth is not configured")
		http.Error(w, "Google OAuth is not configured", http.StatusServiceUnavailable)
		return
	}

	redirectURI := googleRedirectURI(h.AppURL)
	oauthURL := "https://accounts.google.com/o/oauth2/v2/auth?" +
		"client_id=" + url.QueryEscape(h.GoogleClientID) +
		"&redirect_uri=" + url.QueryEscape(redirectURI) +
		"&response_type=code" +
		"&scope=" + url.QueryEscape("email profile https://www.googleapis.com/auth/userinfo.profile https://www.googleapis.com/auth/userinfo.email") +
		"&access_type=online" +
		"&prompt=consent"

	http.Redirect(w, r, oauthURL, http.StatusSeeOther)
}

// GoogleCallback handles the Google OAuth callback.
func (h *AuthHandler) GoogleCallback(w http.ResponseWriter, r *http.Request) {
	// Handle cancellation / error from Google
	if errParam := r.URL.Query().Get("error"); errParam != "" {
		slog.Info("Google callback: user cancelled or error", "value", errParam)
		http.Redirect(w, r, "/auth/login", http.StatusSeeOther)
		return
	}

	code := r.URL.Query().Get("code")
	if code == "" {
		slog.Warn("Google callback: missing authorization code")
		http.Redirect(w, r, "/auth/login", http.StatusSeeOther)
		return
	}

	// Exchange code for access token
	redirectURI := googleRedirectURI(h.AppURL)
	tokenResp, err := h.exchangeGoogleCode(code, redirectURI)
	if err != nil {
		slog.Error("google token exchange error", "error", err)
		http.Error(w, "Failed to authenticate with Google", http.StatusInternalServerError)
		return
	}

	// Fetch user info
	googleUser, err := h.fetchGoogleUserInfo(tokenResp.AccessToken)
	if err != nil {
		slog.Error("google user info error", "error", err)
		http.Error(w, "Failed to get user info from Google", http.StatusInternalServerError)
		return
	}

	email := strings.ToLower(googleUser.Email)
	if email == "" {
		http.Error(w, "No email returned from Google", http.StatusBadRequest)
		return
	}

	// Find or create user
	user, err := h.UserModel.FindByEmail(r.Context(), email)
	if err != nil {
		// Create new user from Google data
		username := strings.Split(email, "@")[0]
		baseUsername := username
		for i := 1; ; i++ {
			unique, chkErr := h.UserModel.CheckUsernameUniqueness(r.Context(), username)
			if chkErr != nil {
				break
			}
			if unique {
				break
			}
			username = baseUsername + strconv.Itoa(i)
		}

		randomPass, _ := models.GenerateRandomToken(16)
		hash, hashErr := models.HashPassword(randomPass)
		if hashErr != nil {
			slog.Error("hash password error", "error", hashErr)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		newUser := &models.User{
			FirstName:     googleUser.FirstName,
			LastName:      googleUser.LastName,
			Email:         email,
			Username:      username,
			PasswordHash:  hash,
			UserType:      "private",
			EmailVerified: true,
			Lang:          "sq",
		}

		userID, createErr := h.UserModel.Create(r.Context(), newUser)
		if createErr != nil {
			slog.Error("create google user error", "error", createErr)
			http.Error(w, "Failed to create account", http.StatusInternalServerError)
			return
		}
		newUser.ID = userID
		user = newUser

		if crErr := h.grantInitialCredits(r.Context(), userID); crErr != nil {
			slog.Error("grant credits error", "error", crErr)
		}

		slog.Info("New user created via Google OAuth: ", "email", email, "user_id", userID)
	}

	middleware.SetUserID(w, r, user.ID)
	middleware.SetLang(w, r, user.Lang)

	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}

// ─── GOOGLE OAUTH API HELPERS ──────────────────────────

type GoogleTokenResponse struct {
	AccessToken string `json:"access_token"`
	IDToken     string `json:"id_token"`
	ExpiresIn   int    `json:"expires_in"`
	TokenType   string `json:"token_type"`
}

type GoogleUserInfo struct {
	Email         string `json:"email"`
	FirstName     string `json:"given_name"`
	LastName      string `json:"family_name"`
	VerifiedEmail bool   `json:"verified_email"`
}

func (h *AuthHandler) exchangeGoogleCode(code, redirectURI string) (*GoogleTokenResponse, error) {
	data := url.Values{
		"code":          {code},
		"client_id":     {h.GoogleClientID},
		"client_secret": {h.GoogleClientSecret},
		"redirect_uri":  {redirectURI},
		"grant_type":    {"authorization_code"},
	}

	resp, err := http.PostForm("https://oauth2.googleapis.com/token", data)
	if err != nil {
		return nil, fmt.Errorf("token request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("token response read failed: %w", err)
	}

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("token endpoint returned %d: %s", resp.StatusCode, string(body))
	}

	var tokenResp GoogleTokenResponse
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return nil, fmt.Errorf("token response parse failed: %w", err)
	}

	return &tokenResp, nil
}

func (h *AuthHandler) fetchGoogleUserInfo(accessToken string) (*GoogleUserInfo, error) {
	req, err := http.NewRequest("GET", "https://www.googleapis.com/oauth2/v2/userinfo", nil)
	if err != nil {
		return nil, fmt.Errorf("userinfo request failed: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("userinfo request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("userinfo response read failed: %w", err)
	}

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("userinfo endpoint returned %d: %s", resp.StatusCode, string(body))
	}

	var userInfo GoogleUserInfo
	if err := json.Unmarshal(body, &userInfo); err != nil {
		return nil, fmt.Errorf("userinfo parse failed: %w", err)
	}

	return &userInfo, nil
}

// ─── LOGOUT ────────────────────────────────────────────

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	middleware.ClearSession(w, r)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// ─── TEMPLATE RENDERER ────────────────────────────────

func (h *AuthHandler) renderTemplate(w http.ResponseWriter, r *http.Request, tmpl string, data map[string]interface{}) {
	if data == nil {
		data = make(map[string]interface{})
	}
	data["Lang"] = middleware.GetLang(r)
	data["IsAuthenticated"] = middleware.IsAuthenticated(r)
	data["UserID"] = middleware.GetUserIDStr(r)
	data["CSRFToken"] = middleware.GetCSRFToken(middleware.SessionIDFromRequest(r))

	// NoIndex for auth pages
	if _, ok := data["SEO"]; !ok {
		data["SEO"] = seo.BuildSEO("Login / Register | PronaAL", "", "", "", "website", true)
	}

	tmplPath := h.TemplateDir + "/" + tmpl
	// Include seo_head partial
	files := []string{tmplPath}
	partialPath := "internal/templates/partials/seo_head.html"
	if _, err := os.Stat(partialPath); err == nil {
		files = append(files, partialPath)
	}
	t, err := template.ParseFiles(files...)
	if err != nil {
		slog.Error("template parse error", "template", tmpl, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.Execute(w, data); err != nil {
		slog.Error("template execute error", "template", tmpl, "error", err)
	}
}

// getLocalised returns a simple inline localised string.
func getLocalised(lang, category, key, fallback string) string {
	messages := map[string]map[string]map[string]string{
		"auth": {
			"required":            {"en": "This field is required.", "al": "Kjo fushë është e detyrueshme.", "it": "Questo campo è obbligatorio."},
			"fields_required":     {"en": "All fields are required.", "al": "Të gjitha fushat janë të detyrueshme.", "it": "Tutti i campi sono obbligatori."},
			"invalid_credentials": {"en": "Invalid username/email or password.", "al": "Emër përdoruesi/email ose fjalëkalim i gabuar.", "it": "Username/email o password non validi."},
			"invalid_email":       {"en": "Please enter a valid email address.", "al": "Ju lutemi shkruani një adresë email të vlefshme.", "it": "Inserisci un indirizzo email valido."},
			"email_taken":         {"en": "This email is already registered.", "al": "Ky email është tashmë i regjistruar.", "it": "Questa email è già registrata."},
			"username_taken":      {"en": "This username is already taken.", "al": "Ky emër përdoruesi është i zënë.", "it": "Questo username è già in uso."},
			"phone_required":      {"en": "Phone number is required for agents.", "al": "Numri i telefonit është i detyrueshëm për agjentët.", "it": "Il numero di telefono è obbligatorio per gli agenti."},
			"password_min":        {"en": "Password must be at least 8 characters.", "al": "Fjalëkalimi duhet të ketë të paktën 8 karaktere.", "it": "La password deve contenere almeno 8 caratteri."},
			"passwords_mismatch":  {"en": "Passwords do not match.", "al": "Fjalëkalimet nuk përputhen.", "it": "Le password non corrispondono."},
			"terms_required":      {"en": "You must agree to the terms and conditions.", "al": "Duhet të pranoni termat dhe kushtet.", "it": "Devi accettare i termini e le condizioni."},
		},
	}

	if cat, ok := messages[category]; ok {
		if k, ok := cat[key]; ok {
			if val, ok := k[lang]; ok && val != "" {
				return val
			}
			if val, ok := k["en"]; ok {
				return val
			}
		}
	}
	return fallback
}
