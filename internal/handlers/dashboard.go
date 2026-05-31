package handlers

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
	"github.com/danyholgerson-jpg/pronal-go/internal/services"
)

// DashboardHandler holds dependencies for the dashboard pages.
type DashboardHandler struct {
	UserModel     *models.UserModel
	ListingModel  *models.ListingModel
	CreditService *services.CreditService
	TemplateDir   string
}

// ─── TEMPLATE HELPERS ─────────────────────────────────────

// templateFuncs returns the custom function map for dashboard templates.
func templateFuncs() template.FuncMap {
	return template.FuncMap{
		"add":        func(a, b int) int { return a + b },
		"formatDate": func(t time.Time) string { return t.Format("02 Jan 2006") },
	}
}

// renderTemplate renders a template that extends dashboard_layout.html.
func (h *DashboardHandler) renderTemplate(w http.ResponseWriter, r *http.Request, tmpl string, data map[string]interface{}) {
	if data == nil {
		data = make(map[string]interface{})
	}
	data["Lang"] = middleware.GetLang(r)
	data["IsAuthenticated"] = middleware.IsAuthenticated(r)
	data["UserID"] = middleware.GetUserIDStr(r)
	data["CurrentPath"] = r.URL.Path

	layoutPath := h.TemplateDir + "/dashboard_layout.html"
	contentPath := h.TemplateDir + "/" + tmpl

	t, err := template.New(filepath.Base(layoutPath)).Funcs(templateFuncs()).ParseFiles(layoutPath, contentPath)
	if err != nil {
		log.Printf("dashboard template parse error: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.Execute(w, data); err != nil {
		log.Printf("dashboard template execute error: %v", err)
	}
}

// ─── AUTH CHECK ──────────────────────────────────────────

func (h *DashboardHandler) requireAuth(w http.ResponseWriter, r *http.Request) bool {
	if !middleware.IsAuthenticated(r) {
		http.Redirect(w, r, "/auth/login", http.StatusSeeOther)
		return false
	}
	return true
}

func (h *DashboardHandler) getUser(w http.ResponseWriter, r *http.Request) *models.User {
	uid := middleware.GetUserID(r)
	user, err := h.UserModel.FindByID(uid)
	if err != nil {
		log.Printf("dashboard: find user error: %v", err)
		http.Error(w, "User not found", http.StatusInternalServerError)
		return nil
	}
	return user
}

// ─── PAGE HANDLERS ───────────────────────────────────────

// ProfilePage renders the user profile edit form.
func (h *DashboardHandler) ProfilePage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}

	success := ""
	if r.URL.Query().Get("success") == "1" {
		success = "Profili u përditësua me sukses."
	}

	h.renderTemplate(w, r, "profile.html", map[string]interface{}{
		"User":      user,
		"PageTitle": "Profili",
		"Success":   success,
	})
}

// MyPostsPage renders the user's listings table.
func (h *DashboardHandler) MyPostsPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}

	uid := user.ID
	filters := map[string][]string{
		"responsable_id": {strconv.Itoa(uid)},
	}
	listings, total, err := h.ListingModel.Search(filters, 0, 1000)
	if err != nil {
		log.Printf("dashboard: search listings error: %v", err)
		listings = []models.Listing{}
		total = 0
	}

	h.renderTemplate(w, r, "my_posts.html", map[string]interface{}{
		"User":      user,
		"Listings":  listings,
		"Total":     total,
		"PageTitle": "Postimet",
	})
}

// NewPostPage renders the create listing form.
func (h *DashboardHandler) NewPostPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}

	// Load available features from DB
	type Feature struct {
		ID   int
		Name string
	}
	features := []Feature{}
	rows, err := h.ListingModel.DB.Query(`SELECT id, name FROM features ORDER BY name`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var f Feature
			if err := rows.Scan(&f.ID, &f.Name); err == nil {
				features = append(features, f)
			}
		}
	}
	if features == nil {
		features = []Feature{}
	}

	h.renderTemplate(w, r, "new_post.html", map[string]interface{}{
		"User":      user,
		"Features":  features,
		"PageTitle": "Krijo postim",
	})
}

// BalancePage renders the credit balance and purchase page.
func (h *DashboardHandler) BalancePage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}

	uid := user.ID
	balance, err := h.CreditService.GetBalance(&uid, nil)
	if err != nil {
		log.Printf("dashboard: get balance error: %v", err)
		balance = 0
	}

	h.renderTemplate(w, r, "balance.html", map[string]interface{}{
		"User":      user,
		"Balance":   balance,
		"PageTitle": "Bilanci",
	})
}

// ─── API HANDLERS ─────────────────────────────────────────

// APIUpdateProfile handles profile form submission (POST).
func (h *DashboardHandler) APIUpdateProfile(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}

	if err := r.ParseMultipartForm(10 << 20); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	firstName := strings.TrimSpace(r.FormValue("first_name"))
	lastName := strings.TrimSpace(r.FormValue("last_name"))
	phone := strings.TrimSpace(r.FormValue("phone"))
	bio := strings.TrimSpace(r.FormValue("bio"))

	if firstName == "" || lastName == "" {
		h.renderTemplate(w, r, "profile.html", map[string]interface{}{
			"User":      user,
			"PageTitle": "Profili",
			"Error":     "Emri dhe mbiemri janë të detyrueshëm.",
		})
		return
	}

	user.FirstName = firstName
	user.LastName = lastName
	user.MobilePhone = phone
	if bio != "" {
		user.Bio = &bio
	} else {
		user.Bio = nil
	}

	if err := h.UserModel.UpdateProfile(user); err != nil {
		log.Printf("dashboard: update profile error: %v", err)
		h.renderTemplate(w, r, "profile.html", map[string]interface{}{
			"User":      user,
			"PageTitle": "Profili",
			"Error":     "Gabim gjatë ruajtjes së profilit.",
		})
		return
	}

	// Handle avatar upload
	file, header, err := r.FormFile("avatar")
	if err == nil {
		defer file.Close()
		ext := filepath.Ext(header.Filename)
		if ext == "" {
			ext = ".jpg"
		}
		avatarPath := fmt.Sprintf("static/uploads/avatars/user_%d%s", user.ID, ext)

		// Ensure directory exists
		os.MkdirAll(filepath.Dir(avatarPath), 0755)

		// Write file
		dst, ferr := os.Create(avatarPath)
		if ferr == nil {
			io.Copy(dst, file)
			dst.Close()

			// Update DB
			if dbErr := h.UserModel.UpdateAvatar(user.ID, avatarPath); dbErr == nil {
				user.AvatarLink = &avatarPath
			}
		}
	}

	http.Redirect(w, r, "/profile?success=1", http.StatusSeeOther)
}

// APIDeletePost handles listing deletion (POST /api/posts/delete).
func (h *DashboardHandler) APIDeletePost(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if !h.requireAuth(w, r) {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Unauthorized",
		})
		return
	}

	user := h.getUser(w, r)
	if user == nil {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "User not found",
		})
		return
	}

	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Bad request",
		})
		return
	}

	idStr := r.FormValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Invalid listing ID",
		})
		return
	}

	// Verify the listing belongs to this user
	listing, err := h.ListingModel.GetByID(id)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Listing not found",
		})
		return
	}

	if listing.ResponsableID == nil || *listing.ResponsableID != user.ID {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "You can only delete your own listings",
		})
		return
	}

	if err := h.ListingModel.Delete(id); err != nil {
		log.Printf("dashboard: delete listing error: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Failed to delete listing",
		})
		return
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": "Listing deleted",
	})
}

// APITransferCredits handles credit transfers (POST /api/balance/transfer).
func (h *DashboardHandler) APITransferCredits(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if !h.requireAuth(w, r) {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Unauthorized"})
		return
	}

	user := h.getUser(w, r)
	if user == nil {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "User not found"})
		return
	}

	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Bad request"})
		return
	}

	amountStr := r.FormValue("amount")
	amount, err := strconv.Atoi(amountStr)
	if err != nil || amount <= 0 {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Invalid amount"})
		return
	}

	toStr := strings.TrimSpace(r.FormValue("to"))
	if toStr == "" {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Recipient is required"})
		return
	}

	// Find recipient — try email first, then ID
	var toUser *models.User
	var findErr error
	if strings.Contains(toStr, "@") {
		toUser, findErr = h.UserModel.FindByEmail(toStr)
	} else {
		toID, convErr := strconv.Atoi(toStr)
		if convErr == nil {
			toUser, findErr = h.UserModel.FindByID(toID)
		}
	}

	if findErr != nil || toUser == nil {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Recipient not found"})
		return
	}

	if toUser.ID == user.ID {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Cannot transfer to yourself"})
		return
	}

	if err := h.CreditService.TransferCredits(user.ID, toUser.ID, amount); err != nil {
		log.Printf("dashboard: transfer credits error: %v", err)
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": err.Error()})
		return
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": fmt.Sprintf("Transferred %d credits to %s", amount, toUser.Email),
	})
}
