package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
	"github.com/danyholgerson-jpg/pronal-go/internal/payment"
	"github.com/danyholgerson-jpg/pronal-go/internal/services"
)

// getDashboardFlags returns agency-related template flags for a user.
func (h *DashboardHandler) getDashboardFlags(user *models.User) (map[string]interface{}, *models.Agency) {
	userType := user.UserType
	if userType == "private" {
		userType = "simple_user"
	}
	flags := map[string]interface{}{
		"UserType":            userType,
		"ShowCreateAgency":    false,
		"ShowMyAgencyProfile": false,
		"IsManager":           false,
		"ShowRequestAgency":   false,
		"AgencyName":          "",
		"AgencyID":            0,
	}

	if user.UserType != "agent" {
		return flags, nil
	}

	showCreateAgency := true
	showMyAgencyProfile := false
	isManager := false
	agencyName := ""
	agencyID := 0
	var agency *models.Agency

	var foundAgencyID sql.NullInt64
	err := h.UserModel.DB.QueryRow(
		`SELECT g.agency_id
		 FROM group_members gm
		 JOIN "groups" g ON g.id = gm.group_id
		 WHERE gm.user_id = $1
		   AND g.is_agency = true
		   AND g.agency_id IS NOT NULL
		   AND gm.status = 'active'
		 LIMIT 1`,
		user.ID,
	).Scan(&foundAgencyID)
	if err != nil && err != sql.ErrNoRows {
		log.Printf("dashboard: check agency membership: %v", err)
	}

	if foundAgencyID.Valid {
		aid := int(foundAgencyID.Int64)
		showMyAgencyProfile = true
		showCreateAgency = false
		agencyID = aid

		var name string
		var mgrID sql.NullInt64
		err := h.UserModel.DB.QueryRow(
			`SELECT name, agency_manager_id FROM agencies WHERE id = $1`, aid,
		).Scan(&name, &mgrID)
		if err != nil {
			log.Printf("dashboard: fetch agency %d: %v", aid, err)
		} else {
			agencyName = name
			if mgrID.Valid && int(mgrID.Int64) == user.ID {
				isManager = true
			}
		}
		if h.AgencyModel != nil {
			agency, _ = h.AgencyModel.GetByID(aid)
		}
	}

	showRequestAgency := false
	if !showMyAgencyProfile {
		var pendingCount int
		err := h.UserModel.DB.QueryRow(
			`SELECT COUNT(*) FROM group_members gm
			 JOIN "groups" g ON g.id = gm.group_id
			 WHERE gm.user_id = $1 AND g.is_agency = true AND gm.status = 'pending'`,
			user.ID,
		).Scan(&pendingCount)
		if err == nil && pendingCount == 0 {
			showRequestAgency = true
		}
	}

	flags["ShowCreateAgency"] = showCreateAgency
	flags["ShowMyAgencyProfile"] = showMyAgencyProfile
	flags["IsManager"] = isManager
	flags["ShowRequestAgency"] = showRequestAgency
	flags["AgencyName"] = agencyName
	flags["AgencyID"] = agencyID
	return flags, agency
}

// DashboardHandler holds dependencies for dashboard page handlers.
type DashboardHandler struct {
	UserModel     *models.UserModel
	ListingModel  *models.ListingModel
	AgencyModel   *models.AgencyModel
	CreditService *services.CreditService
	EmailService  *services.EmailService
	TemplateDir   string
	AppURL        string
}

// ─── TEMPLATE HELPERS ─────────────────────────────────────

// templateFuncs returns the custom function map for dashboard templates.
func templateFuncs() template.FuncMap {
	return template.FuncMap{
		"add":        func(a, b int) int { return a + b },
		"formatDate": func(t time.Time) string { return t.Format("02 Jan 2006") },
		"toJSON":     func(v interface{}) string { b, _ := json.Marshal(v); return string(b) },
		"ne":         func(a, b interface{}) bool { return a != b },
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

	// Default nav values (overridden by individual handlers)
	if _, ok := data["UserType"]; !ok {
		data["UserType"] = "simple_user"
	}
	if _, ok := data["ShowCreateAgency"]; !ok {
		data["ShowCreateAgency"] = false
	}
	if _, ok := data["ShowMyAgencyProfile"]; !ok {
		data["ShowMyAgencyProfile"] = false
	}
	if _, ok := data["ShowRequestAgency"]; !ok {
		data["ShowRequestAgency"] = false
	}
	if _, ok := data["IsManager"]; !ok {
		data["IsManager"] = false
	}
	if _, ok := data["CSRFToken"]; !ok {
		data["CSRFToken"] = middleware.GetCSRFToken(middleware.SessionIDFromRequest(r))
	}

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

// derefStr safely dereferences a *string, returning "" if nil.
func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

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

	// ── Agency membership detection ──────────────────────
	flags, agency := h.getDashboardFlags(user)

	// Fetch manager name if agency exists
	managerName := ""
	if agency != nil && agency.AgencyManagerID != nil {
		var fn, ln string
		err := h.UserModel.DB.QueryRow(
			`SELECT first_name, last_name FROM users WHERE id = $1`, *agency.AgencyManagerID,
		).Scan(&fn, &ln)
		if err == nil {
			managerName = fn + " " + ln
		}
	}

	h.renderTemplate(w, r, "profile.html", map[string]interface{}{
		"User":                user,
		"PageTitle":           "Profili",
		"Success":             success,
		"ShowCreateAgency":    flags["ShowCreateAgency"],
		"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
		"IsManager":           flags["IsManager"],
		"AgencyName":          flags["AgencyName"],
		"AgencyID":            flags["AgencyID"],
		"UserType":            flags["UserType"],
		"ShowRequestAgency":   flags["ShowRequestAgency"],
		"Agency":              agency,
		"ManagerName":         managerName,
	})
}

// AgencyProfilePage renders the agency profile view/edit.
func (h *DashboardHandler) AgencyProfilePage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) { return }
	user := h.getUser(w, r)
	if user == nil { return }
	flags, agency := h.getDashboardFlags(user)
	managerName := ""
	if agency != nil && agency.AgencyManagerID != nil {
		var fn, ln string
		h.UserModel.DB.QueryRow(`SELECT first_name, last_name FROM users WHERE id = $1`, *agency.AgencyManagerID).Scan(&fn, &ln)
		managerName = fn + " " + ln
	}
	h.renderTemplate(w, r, "agency_profile.html", map[string]interface{}{
		"User": user, "PageTitle": "Profili i Agjencisë",
		"IsManager": flags["IsManager"], "Agency": agency, "ManagerName": managerName,
		"UserType": flags["UserType"],
		"ShowCreateAgency": flags["ShowCreateAgency"], "ShowRequestAgency": flags["ShowRequestAgency"],
		"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
	})
}

// ColleaguesPage renders the team members page.
func (h *DashboardHandler) ColleaguesPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) { return }
	user := h.getUser(w, r)
	if user == nil { return }
	flags, _ := h.getDashboardFlags(user)
	h.renderTemplate(w, r, "colleagues.html", map[string]interface{}{
		"User": user, "PageTitle": "Anëtarët e Ekipit",
		"IsManager": flags["IsManager"],
		"UserType": flags["UserType"],
		"AgencyID": flags["AgencyID"],
		"ShowCreateAgency": flags["ShowCreateAgency"], "ShowRequestAgency": flags["ShowRequestAgency"],
		"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
	})
}

// AgencyRequestsPage renders the membership requests page.
func (h *DashboardHandler) AgencyRequestsPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) { return }
	user := h.getUser(w, r)
	if user == nil { return }
	flags, _ := h.getDashboardFlags(user)
	h.renderTemplate(w, r, "membership_requests.html", map[string]interface{}{
		"User": user, "PageTitle": "Kërkesa Anëtarësimi",
		"IsManager": flags["IsManager"],
		"UserType": flags["UserType"],
		"AgencyID": flags["AgencyID"],
		"ShowCreateAgency": flags["ShowCreateAgency"], "ShowRequestAgency": flags["ShowRequestAgency"],
		"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
	})
}

// AgencyPostsPage renders the agency posts page.
func (h *DashboardHandler) AgencyPostsPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) { return }
	user := h.getUser(w, r)
	if user == nil { return }
	flags, _ := h.getDashboardFlags(user)
	h.renderTemplate(w, r, "agency_posts_page.html", map[string]interface{}{
		"User": user, "PageTitle": "Postimet e Agjencisë",
		"IsManager": flags["IsManager"],
		"UserType": flags["UserType"],
		"AgencyID": flags["AgencyID"],
		"ShowCreateAgency": flags["ShowCreateAgency"], "ShowRequestAgency": flags["ShowRequestAgency"],
		"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
	})
}

// ManualPage renders the agent manual page.
func (h *DashboardHandler) ManualPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) { return }
	user := h.getUser(w, r)
	if user == nil { return }
	flags, _ := h.getDashboardFlags(user)
	h.renderTemplate(w, r, "agents_manual.html", map[string]interface{}{
		"User": user, "PageTitle": "Manuali i Agjentit",
		"UserType": flags["UserType"],
		"ShowCreateAgency": flags["ShowCreateAgency"], "ShowRequestAgency": flags["ShowRequestAgency"],
		"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"], "IsManager": flags["IsManager"],
	})
}

// CreateAgencyPage renders the create agency form.
func (h *DashboardHandler) CreateAgencyPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) { return }
	user := h.getUser(w, r)
	if user == nil { return }
	flags, _ := h.getDashboardFlags(user)
	h.renderTemplate(w, r, "create_agency.html", map[string]interface{}{
		"User": user, "PageTitle": "Krijo Agjensi",
		"ShowCreateAgency": flags["ShowCreateAgency"],
		"UserType": flags["UserType"],
		"ShowRequestAgency": flags["ShowRequestAgency"], "ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
		"IsManager": flags["IsManager"],
	})
}

// RequestAgencyPage renders the request agency membership page.
func (h *DashboardHandler) RequestAgencyPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) { return }
	user := h.getUser(w, r)
	if user == nil { return }
	flags, _ := h.getDashboardFlags(user)
	h.renderTemplate(w, r, "request_agency.html", map[string]interface{}{
		"User": user, "PageTitle": "Kërko Anëtarësim",
		"ShowRequestAgency": flags["ShowRequestAgency"],
		"UserType": flags["UserType"],
		"ShowCreateAgency": flags["ShowCreateAgency"], "ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
		"IsManager": flags["IsManager"],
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
		"responsable_id":      {strconv.Itoa(uid)},
		"_skip_status_filter": {"true"},
	}
	listings, total, err := h.ListingModel.Search(filters, 0, 1000)
	if err != nil {
		log.Printf("dashboard: search listings error: %v", err)
		listings = []models.Listing{}
		total = 0
	}

	// Server-side sorting
	sortCol := r.URL.Query().Get("sort")
	sortDir := r.URL.Query().Get("dir")
	if sortDir != "asc" && sortDir != "desc" {
		sortDir = "desc"
	}
	if sortCol == "" {
		sortCol = "date"
		sortDir = "desc"
	}
	sort.Slice(listings, func(i, j int) bool {
		var less bool
		a, b := listings[i], listings[j]
		switch sortCol {
		case "title":
			less = strings.ToLower(a.Title) < strings.ToLower(b.Title)
		case "desc":
			less = strings.ToLower(derefStr(a.Description)) < strings.ToLower(derefStr(b.Description))
		case "type":
			less = a.OfferType < b.OfferType
		case "prop":
			less = a.Type < b.Type
		case "status":
			less = a.Status < b.Status
		case "num":
			less = a.ID < b.ID
		default:
			less = a.CreatedAt.Before(b.CreatedAt)
		}
		if sortDir == "desc" {
			return !less
		}
		return less
	})

	success := ""
	if r.URL.Query().Get("created") == "1" {
		success = "Postimi u krijua me sukses."
	}

	flags, _ := h.getDashboardFlags(user)

	h.renderTemplate(w, r, "my_posts.html", map[string]interface{}{
		"User":                user,
		"Listings":            listings,
		"Total":               total,
		"PageTitle":           "Postimet",
		"Success":             success,
		"SortCol":             sortCol,
		"SortDir":             sortDir,
		"UserType":            flags["UserType"],
		"ShowCreateAgency":    flags["ShowCreateAgency"],
		"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
		"IsManager":           flags["IsManager"],
		"ShowRequestAgency":   flags["ShowRequestAgency"],
		"AgencyName":          flags["AgencyName"],
		"AgencyID":            flags["AgencyID"],
	})
}

// MyPostsSimplePage renders the simple user's my-posts page (GET /my-posts).
func (h *DashboardHandler) MyPostsSimplePage(w http.ResponseWriter, r *http.Request) {
	// Delegate to MyPostsPage — same logic, different URL
	h.MyPostsPage(w, r)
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
	features, err := h.ListingModel.GetFeatures()
	if err != nil {
		log.Printf("dashboard: get features error: %v", err)
		features = []models.Feature{}
	}

	flags, _ := h.getDashboardFlags(user)

	h.renderTemplate(w, r, "new_post.html", map[string]interface{}{
		"User":                user,
		"Features":            features,
		"PageTitle":           "Krijo postim",
		"UserType":            flags["UserType"],
		"ShowCreateAgency":    flags["ShowCreateAgency"],
		"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
		"IsManager":           flags["IsManager"],
		"ShowRequestAgency":   flags["ShowRequestAgency"],
		"AgencyName":          flags["AgencyName"],
		"AgencyID":            flags["AgencyID"],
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

	flags, _ := h.getDashboardFlags(user)

	// Merge payment gateway template data (Packages, StripeEnabled, NexaPayEnabled)
	payData := payment.CreditsPageData()

	h.renderTemplate(w, r, "balance.html", map[string]interface{}{
		"User":                user,
		"Balance":             balance,
		"PageTitle":           "Bilanci",
		"UserType":            flags["UserType"],
		"ShowCreateAgency":    flags["ShowCreateAgency"],
		"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
		"IsManager":           flags["IsManager"],
		"ShowRequestAgency":   flags["ShowRequestAgency"],
		"AgencyName":          flags["AgencyName"],
		"AgencyID":            flags["AgencyID"],
		"Packages":            payData["Packages"],
		"StripeEnabled":       payData["StripeEnabled"],
		"NexaPayEnabled":      payData["NexaPayEnabled"],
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
	email := strings.TrimSpace(strings.ToLower(r.FormValue("email")))
	phone := strings.TrimSpace(r.FormValue("phone"))
	bio := strings.TrimSpace(r.FormValue("bio"))

	if firstName == "" || lastName == "" {
		flags, _ := h.getDashboardFlags(user)
		h.renderTemplate(w, r, "profile.html", map[string]interface{}{
			"User":                user,
			"PageTitle":           "Profili",
			"Error":               "Emri dhe mbiemri janë të detyrueshëm.",
			"UserType":            flags["UserType"],
			"ShowCreateAgency":    flags["ShowCreateAgency"],
			"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
			"IsManager":           flags["IsManager"],
			"ShowRequestAgency":   flags["ShowRequestAgency"],
			"AgencyName":          flags["AgencyName"],
			"AgencyID":            flags["AgencyID"],
		})
		return
	}

	// Get old email from DB to detect changes
	currentUser, _ := h.UserModel.FindByID(user.ID)
	oldEmail := ""
	if currentUser != nil {
		oldEmail = currentUser.Email
	}

	user.FirstName = firstName
	user.LastName = lastName
	user.MobilePhone = phone
	if email != "" {
		user.Email = email
	}
	if bio != "" {
		user.Bio = &bio
	} else {
		user.Bio = nil
	}

	if err := h.UserModel.UpdateProfile(user, oldEmail); err != nil {
		log.Printf("dashboard: update profile error: %v", err)
		flags, _ := h.getDashboardFlags(user)
		h.renderTemplate(w, r, "profile.html", map[string]interface{}{
			"User":                user,
			"PageTitle":           "Profili",
			"Error":               "Gabim gjatë ruajtjes së profilit.",
			"UserType":            flags["UserType"],
			"ShowCreateAgency":    flags["ShowCreateAgency"],
			"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
			"IsManager":           flags["IsManager"],
			"ShowRequestAgency":   flags["ShowRequestAgency"],
			"AgencyName":          flags["AgencyName"],
			"AgencyID":            flags["AgencyID"],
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

	if listing.ResponsableID == nil || (*listing.ResponsableID != user.ID && !h.isUserAgencyManagerForListing(user.ID, id)) {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "You can only delete your own listings or agency listings",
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

// APISendVerificationEmail sends an OTP code to the user's email for verification.
// POST /api/profile/send-verification-email
func (h *DashboardHandler) APISendVerificationEmail(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}

	if user.EmailVerified {
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Email already verified."})
		return
	}

	// Generate a 6-digit OTP
	otp := fmt.Sprintf("%06d", time.Now().UnixNano()%1000000)
	if otpInt, err := strconv.Atoi(otp); err == nil {
		otp = fmt.Sprintf("%06d", otpInt)
	} else {
		otp = fmt.Sprintf("%06d", time.Now().UnixMilli()%1000000)
	}

	expires := time.Now().Add(15 * time.Minute)
	_, err := h.UserModel.DB.Exec(
		`UPDATE users SET email_verify_token = $1, email_verify_expires = $2 WHERE id = $3`,
		otp, expires, user.ID,
	)
	if err != nil {
		log.Printf("verification: store otp error: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Failed to save OTP."})
		return
	}

	if err := h.EmailService.SendEmailVerificationOTP(user.Email, otp); err != nil {
		log.Printf("verification: send email error: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Failed to send verification email."})
		return
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":          true,
		"message":          "Verification code sent to " + user.Email,
		"verification_otp": otp,
	})
}

// APIVerifyEmailOTP validates a 6-digit OTP sent to the user's email.
// POST /api/profile/verify-email-otp
func (h *DashboardHandler) APIVerifyEmailOTP(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}

	if user.EmailVerified {
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Email already verified."})
		return
	}

	otp := strings.TrimSpace(r.FormValue("otp"))
	// Strip non-digits
	otp = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, otp)

	if len(otp) != 6 {
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Please enter the 6-digit code from your email."})
		return
	}

	// Re-fetch user to get current stored token/expiry
	current, err := h.UserModel.FindByID(user.ID)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "User not found."})
		return
	}

	if current.EmailVerifyToken == nil || current.EmailVerifyExpires == nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "No code was sent. Click \"Verifiko\" first."})
		return
	}

	if time.Now().After(*current.EmailVerifyExpires) {
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Code expired. Please request a new one."})
		return
	}

	if *current.EmailVerifyToken != otp {
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Invalid code. Please try again."})
		return
	}

	_, err = h.UserModel.DB.Exec(
		`UPDATE users SET email_verified = true, email_verify_token = NULL, email_verify_expires = NULL WHERE id = $1`,
		user.ID,
	)
	if err != nil {
		log.Printf("verification: set verified error: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Database error."})
		return
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": "Email verified successfully.",
	})
}
