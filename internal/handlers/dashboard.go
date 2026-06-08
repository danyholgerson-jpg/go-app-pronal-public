package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log/slog"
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
func (h *DashboardHandler) getDashboardFlags(ctx context.Context, user *models.User) (map[string]interface{}, *models.Agency) {
	userType := user.UserType
	if userType == "private" {
		userType = "simple_user"
	}
	flags := map[string]interface{}{
		"UserType":            userType,
		"ShowNewPost":         true,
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
	err := h.UserModel.DB.QueryRowContext(ctx,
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
		slog.Error("dashboard: check agency membership", "error", err)
	}

	if foundAgencyID.Valid {
		aid := int(foundAgencyID.Int64)
		showMyAgencyProfile = true
		showCreateAgency = false
		agencyID = aid

		var name string
		var mgrID sql.NullInt64
		err := h.UserModel.DB.QueryRowContext(ctx,
			`SELECT name, agency_manager_id FROM agencies WHERE id = $1`, aid,
		).Scan(&name, &mgrID)
		if err != nil {
			slog.Error("dashboard: fetch agency error", "agency_id", aid, "error", err)
		} else {
			agencyName = name
			if mgrID.Valid && int(mgrID.Int64) == user.ID {
				isManager = true
			}
		}
		if h.AgencyModel != nil {
			agency, _ = h.AgencyModel.GetByID(ctx, aid)
		}
	}

	showRequestAgency := false
	if !showMyAgencyProfile {
		var pendingCount int
		err := h.UserModel.DB.QueryRowContext(ctx,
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
	MediaDir      string
}

// ─── TEMPLATE HELPERS ─────────────────────────────────────

// templateFuncs returns the custom function map for dashboard templates.
func templateFuncs() template.FuncMap {
	return template.FuncMap{
		"add":        func(a, b int) int { return a + b },
		"formatDate": func(t time.Time) string { return t.Format("02 Jan 2006") },
		"toJSON":     func(v interface{}) string { b, _ := json.Marshal(v); return string(b) },
		"ne":         func(a, b interface{}) bool { return a != b },
		"thumbUrl":   func(url string) string { return strings.Replace(strings.Replace(url, "original_img", "thumb", 1), "medium_img", "thumb", 1) },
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
	if _, ok := data["ShowNewPost"]; !ok {
		data["ShowNewPost"] = true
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
		slog.Error("dashboard template parse error", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.Execute(w, data); err != nil {
		slog.Error("dashboard template execute error", "error", err)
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
	user, err := h.UserModel.FindByID(r.Context(), uid)
	if err != nil {
		slog.Error("dashboard: find user error", "error", err)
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
	flags, agency := h.getDashboardFlags(r.Context(), user)

	// Fetch manager name if agency exists
	managerName := ""
	if agency != nil && agency.AgencyManagerID != nil {
		var fn, ln string
		err := h.UserModel.DB.QueryRowContext(r.Context(),
			`SELECT first_name, last_name FROM users WHERE id = $1`, *agency.AgencyManagerID,
		).Scan(&fn, &ln)
		if err == nil {
			managerName = fn + " " + ln
		}
	}

	// ── Compute initials for avatar ─────────────────────
	initials := ""
	if len(user.FirstName) > 0 {
		initials = strings.ToUpper(string(user.FirstName[0]))
	}
	if len(user.LastName) > 0 {
		initials += strings.ToUpper(string(user.LastName[0]))
	}
	if initials == "" {
		initials = "?"
	}

	// ── Avatar audit status ─────────────────────
	avatarStatus := ""
	avatarReason := ""
	h.UserModel.DB.QueryRowContext(r.Context(),
		`SELECT audit_status, COALESCE(reason_failed, '') FROM media_manager WHERE user_id = $1 AND avatar = true ORDER BY id DESC LIMIT 1`,
		user.ID,
	).Scan(&avatarStatus, &avatarReason)

	h.renderTemplate(w, r, "profile.html", map[string]interface{}{
		"User":                user,
		"PageTitle":           "Profili",
		"Success":             success,
		"Initials":            initials,
		"AvatarStatus":        avatarStatus,
		"AvatarReason":        avatarReason,
		"ShowCreateAgency":    flags["ShowCreateAgency"],
		"ShowNewPost":         flags["ShowNewPost"],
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
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}
	flags, agency := h.getDashboardFlags(r.Context(), user)
	managerName := ""
	if agency != nil && agency.AgencyManagerID != nil {
		var fn, ln string
		h.UserModel.DB.QueryRowContext(r.Context(), `SELECT first_name, last_name FROM users WHERE id = $1`, *agency.AgencyManagerID).Scan(&fn, &ln)
		managerName = fn + " " + ln
	}

	// ── Logo audit status ─────────────────────
	logoStatus := ""
	logoReason := ""
	if agency != nil {
		h.UserModel.DB.QueryRowContext(r.Context(),
			`SELECT audit_status, COALESCE(reason_failed, '') FROM media_manager WHERE agency_id = $1 AND avatar = true ORDER BY id DESC LIMIT 1`,
			agency.ID,
		).Scan(&logoStatus, &logoReason)
	}

	h.renderTemplate(w, r, "agency_profile.html", map[string]interface{}{
		"User": user, "PageTitle": "Profili i Agjencisë",
		"IsManager": flags["IsManager"], "Agency": agency, "ManagerName": managerName,
		"UserType":         flags["UserType"],
		"ShowCreateAgency": flags["ShowCreateAgency"], "ShowRequestAgency": flags["ShowRequestAgency"],
		"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
		"LogoStatus":          logoStatus,
		"LogoReason":          logoReason,
	})
}

// ColleaguesPage renders the team members page.
func (h *DashboardHandler) ColleaguesPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}
	flags, _ := h.getDashboardFlags(r.Context(), user)
	h.renderTemplate(w, r, "colleagues.html", map[string]interface{}{
		"User": user, "PageTitle": "Anëtarët e Ekipit",
		"IsManager":        flags["IsManager"],
		"UserType":         flags["UserType"],
		"AgencyID":         flags["AgencyID"],
		"ShowCreateAgency": flags["ShowCreateAgency"], "ShowRequestAgency": flags["ShowRequestAgency"],
		"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
	})
}

// AgencyRequestsPage renders the membership requests page.
func (h *DashboardHandler) AgencyRequestsPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}
	flags, _ := h.getDashboardFlags(r.Context(), user)
	h.renderTemplate(w, r, "membership_requests.html", map[string]interface{}{
		"User": user, "PageTitle": "Kërkesa Anëtarësimi",
		"IsManager":        flags["IsManager"],
		"UserType":         flags["UserType"],
		"AgencyID":         flags["AgencyID"],
		"ShowCreateAgency": flags["ShowCreateAgency"], "ShowRequestAgency": flags["ShowRequestAgency"],
		"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
	})
}

// AgencyPostsPage renders the agency posts page.
func (h *DashboardHandler) AgencyPostsPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}
	flags, _ := h.getDashboardFlags(r.Context(), user)
	h.renderTemplate(w, r, "agency_posts_page.html", map[string]interface{}{
		"User": user, "PageTitle": "Postimet e Agjencisë",
		"IsManager":        flags["IsManager"],
		"UserType":         flags["UserType"],
		"AgencyID":         flags["AgencyID"],
		"ShowCreateAgency": flags["ShowCreateAgency"], "ShowRequestAgency": flags["ShowRequestAgency"],
		"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
	})
}

// ManualPage renders the agent manual page.
func (h *DashboardHandler) ManualPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}
	flags, _ := h.getDashboardFlags(r.Context(), user)
	h.renderTemplate(w, r, "agents_manual.html", map[string]interface{}{
		"User": user, "PageTitle": "Manuali i Agjentit",
		"UserType":         flags["UserType"],
		"ShowCreateAgency": flags["ShowCreateAgency"], "ShowRequestAgency": flags["ShowRequestAgency"],
		"ShowNewPost": flags["ShowNewPost"],
		"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"], "IsManager": flags["IsManager"],
	})
}

// CreateAgencyPage renders the create agency form.
func (h *DashboardHandler) CreateAgencyPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}
	flags, _ := h.getDashboardFlags(r.Context(), user)
	h.renderTemplate(w, r, "create_agency.html", map[string]interface{}{
		"User": user, "PageTitle": "Krijo Agjensi",
		"ShowCreateAgency":  flags["ShowCreateAgency"],
		"UserType":          flags["UserType"],
		"ShowRequestAgency": flags["ShowRequestAgency"], "ShowNewPost": flags["ShowNewPost"], "ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
		"IsManager": flags["IsManager"],
	})
}

// RequestAgencyPage renders the request agency membership page.
func (h *DashboardHandler) RequestAgencyPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}
	flags, _ := h.getDashboardFlags(r.Context(), user)
	h.renderTemplate(w, r, "request_agency.html", map[string]interface{}{
		"User": user, "PageTitle": "Kërko Anëtarësim",
		"ShowRequestAgency": flags["ShowRequestAgency"],
		"UserType":          flags["UserType"],
		"ShowCreateAgency":  flags["ShowCreateAgency"], "ShowNewPost": flags["ShowNewPost"], "ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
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
	listings, total, err := h.ListingModel.Search(r.Context(), filters, 0, 1000)
	if err != nil {
		slog.Error("dashboard: search listings error", "error", err)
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

	flags, _ := h.getDashboardFlags(r.Context(), user)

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
		"ShowNewPost":         flags["ShowNewPost"],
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
	features, err := h.ListingModel.GetFeatures(r.Context())
	if err != nil {
		slog.Error("dashboard: get features error", "error", err)
		features = []models.Feature{}
	}

	flags, _ := h.getDashboardFlags(r.Context(), user)

	h.renderTemplate(w, r, "new_post.html", map[string]interface{}{
		"User":                user,
		"Features":            features,
		"PageTitle":           "Krijo postim",
		"UserType":            flags["UserType"],
		"ShowCreateAgency":    flags["ShowCreateAgency"],
		"ShowNewPost":         flags["ShowNewPost"],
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
	flags, _ := h.getDashboardFlags(r.Context(), user)

	balance, err := h.CreditService.GetBalance(r.Context(), &uid, nil)
	if err != nil {
		slog.Error("dashboard: get balance error", "error", err)
		balance = 0
	}

	// If user is an agency member, also show agency balance
	agencyBal := 0
	if aid, ok := flags["AgencyID"].(int); ok && aid > 0 {
		agencyBal, err = h.CreditService.GetBalance(r.Context(), nil, &aid)
		if err != nil {
			slog.Error("dashboard: get agency balance error", "error", err)
			agencyBal = 0
		}
		// When part of an agency, the usable balance is the agency balance
		if agencyBal > 0 {
			balance = agencyBal
		}
	}

	// Merge payment gateway template data (Packages, StripeEnabled, NexaPayEnabled)
	payData := payment.CreditsPageData()

	h.renderTemplate(w, r, "balance.html", map[string]interface{}{
		"User":                user,
		"Balance":             balance,
		"AgencyBalance":       agencyBal,
		"PageTitle":           "Bilanci",
		"UserType":            flags["UserType"],
		"ShowCreateAgency":    flags["ShowCreateAgency"],
		"ShowNewPost":         flags["ShowNewPost"],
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

// FavoritesPage renders the user's favorited listings.
func (h *DashboardHandler) FavoritesPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}

	flags, _ := h.getDashboardFlags(r.Context(), user)

	h.renderTemplate(w, r, "favorites.html", map[string]interface{}{
		"User":        user,
		"Lang":        user.Lang,
		"UserType":    flags["UserType"],
		"PageTitle":   "Të preferuarat",
		"CurrentPath": r.URL.Path,
		"ShowNewPost": flags["ShowNewPost"],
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
	hasWhatsApp := r.FormValue("has_whatsapp") == "1"

	if firstName == "" || lastName == "" {
		flags, _ := h.getDashboardFlags(r.Context(), user)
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
	currentUser, _ := h.UserModel.FindByID(r.Context(), user.ID)
	oldEmail := ""
	if currentUser != nil {
		oldEmail = currentUser.Email
	}

	user.FirstName = firstName
	user.LastName = lastName
	user.MobilePhone = phone
	user.HasWhatsApp = hasWhatsApp
	if email != "" {
		user.Email = email
	}
	if bio != "" {
		user.Bio = &bio
	} else {
		user.Bio = nil
	}

	if err := h.UserModel.UpdateProfile(r.Context(), user, oldEmail); err != nil {
		slog.Error("dashboard: update profile error", "error", err)
		flags, _ := h.getDashboardFlags(r.Context(), user)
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
		filename := fmt.Sprintf("avatar_%d_%d%s", user.ID, time.Now().UnixNano(), ext)

		// Save original
		origPath := h.MediaDir + "/original_img/" + filename
		os.MkdirAll(filepath.Dir(origPath), 0755)
		dst, ferr := os.Create(origPath)
		if ferr == nil {
			io.Copy(dst, file)
			dst.Close()

			// Create medium (1000px)
			medPath := h.MediaDir + "/medium_img/" + filename
			os.MkdirAll(filepath.Dir(medPath), 0755)
			if err := resizeAndSave(origPath, medPath, 1000); err != nil {
				copyFile(origPath, medPath)
			}

			// Create thumb (500px)
			thumbDir := h.MediaDir + "/thumb/"
			os.MkdirAll(thumbDir, 0755)
			thumbPath := thumbDir + filename
			if err := resizeAndSave(origPath, thumbPath, 500); err != nil {
				copyFile(origPath, thumbPath)
			}

			mediaURL := "media/img/original_img/" + filename

			// Mark old avatars as to_be_deleted in media_manager
			h.UserModel.DB.ExecContext(r.Context(),
				`UPDATE media_manager SET status = 'to_be_deleted' WHERE user_id = $1 AND avatar = true`,
				user.ID,
			)

			// Delete old avatar files from disk
			oldRows, oldErr := h.UserModel.DB.QueryContext(r.Context(),
				`SELECT media_url FROM media_manager WHERE user_id = $1 AND avatar = true AND status = 'to_be_deleted'`,
				user.ID,
			)
			if oldErr == nil {
				for oldRows.Next() {
					var oldURL string
					oldRows.Scan(&oldURL)
					if oldURL != "" {
						parts := strings.Split(oldURL, "/")
						if len(parts) > 0 {
							oldFn := parts[len(parts)-1]
							for _, dir := range []string{h.MediaDir + "/original_img/", h.MediaDir + "/medium_img/", h.MediaDir + "/thumb/"} {
								os.Remove(dir + oldFn)
							}
						}
					}
				}
				oldRows.Close()
			}

			// Insert new avatar into media_manager with to_audit=true
			h.UserModel.DB.ExecContext(r.Context(),
				`INSERT INTO media_manager (media_url, user_id, avatar, to_audit) VALUES ($1, $2, true, true)`,
				mediaURL, user.ID,
			)

			// Update user's avatar_link in users table
			if dbErr := h.UserModel.UpdateAvatar(r.Context(), user.ID, mediaURL); dbErr == nil {
				user.AvatarLink = &mediaURL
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
	listing, err := h.ListingModel.GetByID(r.Context(), id)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Listing not found",
		})
		return
	}

	if listing.ResponsableID == nil || (*listing.ResponsableID != user.ID && !h.isUserAgencyManagerForListing(r.Context(), user.ID, id)) {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "You can only delete your own listings or agency listings",
		})
		return
	}

	if err := h.ListingModel.Delete(r.Context(), id); err != nil {
		slog.Error("dashboard: delete listing error", "error", err)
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

// APISearchUsers searches users by email prefix for autocomplete.
// GET /api/users/search?q=
func (h *DashboardHandler) APISearchUsers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" || len(query) < 1 {
		json.NewEncoder(w).Encode([]interface{}{})
		return
	}

	users, err := h.UserModel.SearchByEmail(r.Context(), query, 10)
	if err != nil {
		slog.Error("search users error", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": "Search failed"})
		return
	}

	type userResult struct {
		ID        int    `json:"id"`
		Email     string `json:"email"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
	}

	results := make([]userResult, 0, len(users))
	for _, u := range users {
		results = append(results, userResult{
			ID:        u.ID,
			Email:     u.Email,
			FirstName: u.FirstName,
			LastName:  u.LastName,
		})
	}

	json.NewEncoder(w).Encode(results)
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
		toUser, findErr = h.UserModel.FindByEmail(r.Context(), toStr)
	} else {
		toID, convErr := strconv.Atoi(toStr)
		if convErr == nil {
			toUser, findErr = h.UserModel.FindByID(r.Context(), toID)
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

	// Allow any active user to transfer credits
	if !user.Active {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Account is not active."})
		return
	}

	// Recipient must be an active user
	if !toUser.Active {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Recipient must be an active user."})
		return
	}

	if err := h.CreditService.TransferCredits(r.Context(), user.ID, toUser.ID, amount); err != nil {
		slog.Error("dashboard: transfer credits error", "error", err)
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
	_, err := h.UserModel.DB.ExecContext(r.Context(),
		`UPDATE users SET email_verify_token = $1, email_verify_expires = $2 WHERE id = $3`,
		otp, expires, user.ID,
	)
	if err != nil {
		slog.Error("verification: store otp error", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Failed to save OTP."})
		return
	}

	if err := h.EmailService.SendEmailVerificationOTP(user.Email, otp); err != nil {
		slog.Error("verification: send email error", "error", err)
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
	current, err := h.UserModel.FindByID(r.Context(), user.ID)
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

	_, err = h.UserModel.DB.ExecContext(r.Context(),
		`UPDATE users SET email_verified = true, email_verify_token = NULL, email_verify_expires = NULL WHERE id = $1`,
		user.ID,
	)
	if err != nil {
		slog.Error("verification: set verified error", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Database error."})
		return
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": "Email verified successfully.",
	})
}

// APIUpgradeUserSimple upgrades a simple user to agent type.
// POST /api/user/upgrade-simple
func (h *DashboardHandler) APIUpgradeUserSimple(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
		return
	}

	uid := middleware.GetUserID(r)

	var userType string
	err := h.UserModel.DB.QueryRowContext(r.Context(),
		`SELECT user_type FROM users WHERE id = $1`, uid,
	).Scan(&userType)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Përdoruesi nuk u gjet.",
		})
		return
	}

	if userType != "private" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Vetëm përdoruesit privat mund të bëhen agjent.",
		})
		return
	}

	// Check if email is verified
	var emailVerified bool
	err = h.UserModel.DB.QueryRowContext(r.Context(),
		`SELECT email_verified FROM users WHERE id = $1`, uid,
	).Scan(&emailVerified)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Përdoruesi nuk u gjet.",
		})
		return
	}
	if !emailVerified {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Duhet të verifikoni email-in tuaj përpara se të bëheni agjent. Verifikoni email-in nga faqja e profilit.",
		})
		return
	}

	_, err = h.UserModel.DB.ExecContext(r.Context(),
		`UPDATE users SET user_type = 'agent' WHERE id = $1`, uid,
	)
	if err != nil {
		slog.Error("upgrade user simple error", "error", err)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Ndërrimi i rolit dështoi.",
		})
		return
	}

	// Cleanup: delete all simple user's listings, media files, and media_manager records
	// Get listing images first
	imgRows, imgErr := h.UserModel.DB.QueryContext(r.Context(),
		`SELECT id, image, images FROM listings WHERE responsable_id = $1`, uid,
	)
	if imgErr == nil {
		var filenames []string
		var listingIDs []int
		for imgRows.Next() {
			var id int
			var image, images *string
			if err := imgRows.Scan(&id, &image, &images); err != nil {
				continue
			}
			listingIDs = append(listingIDs, id)
			if image != nil && *image != "" {
				filenames = append(filenames, *image)
			}
			if images != nil && *images != "" {
				var imgList []string
				if json.Unmarshal([]byte(*images), &imgList) == nil {
					filenames = append(filenames, imgList...)
				}
			}
		}
		imgRows.Close()

		// Delete media files from disk
		for _, fn := range filenames {
			for _, dir := range []string{h.MediaDir + "/original_img/", h.MediaDir + "/medium_img/", h.MediaDir + "/thumb/"} {
				// Try direct path and sharded paths
				os.Remove(dir + fn)
				// Try with a common shard prefix (first 2 chars of filename)
				if len(fn) >= 2 {
					os.Remove(dir + fn[:2] + "/" + fn)
				}
			}
		}

		// Delete media_manager records for those listings
		for _, lid := range listingIDs {
			h.UserModel.DB.ExecContext(r.Context(),
				`DELETE FROM media_manager WHERE listing_id = $1`, lid,
			)
		}

		// Delete the listings
		h.UserModel.DB.ExecContext(r.Context(),
			`DELETE FROM listings WHERE responsable_id = $1`, uid,
		)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": "Llogaria juaj tani është agjent. Mund të krijoni një agjenci dhe të listoni prona si agjent.",
	})
}

// APIDeleteAccountSimple deletes a simple user's account with full cleanup.
// POST /api/user/delete-account-simple
func (h *DashboardHandler) APIDeleteAccountSimple(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
		return
	}

	uid := middleware.GetUserID(r)

	var userType string
	err := h.UserModel.DB.QueryRowContext(r.Context(),
		`SELECT user_type FROM users WHERE id = $1`, uid,
	).Scan(&userType)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Përdoruesi nuk u gjet.",
		})
		return
	}
	if userType != "private" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Vetëm përdoruesit privat mund të fshijnë llogarinë nga kjo faqe.",
		})
		return
	}

	tx, err := h.UserModel.DB.Begin()
	if err != nil {
		slog.Error("delete account begin tx error", "error", err)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Fshirja e llogarisë dështoi.",
		})
		return
	}
	defer tx.Rollback()

	// Step 1: Get all listing IDs and image filenames for this user
	rows, err := tx.QueryContext(r.Context(), `SELECT id, image, images FROM listings WHERE responsable_id = $1`, uid)
	if err != nil {
		slog.Error("delete account query listings error", "error", err)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Fshirja e llogarisë dështoi.",
		})
		return
	}

	var filenames []string
	for rows.Next() {
		var id int
		var image *string
		var images *string
		if err := rows.Scan(&id, &image, &images); err != nil {
			continue
		}
		if image != nil && *image != "" {
			filenames = append(filenames, *image)
		}
		if images != nil && *images != "" {
			var imgList []string
			if err := json.Unmarshal([]byte(*images), &imgList); err == nil {
				filenames = append(filenames, imgList...)
			}
		}
	}
	rows.Close()

	// Step 2: Get avatar media from media_manager
	avatarRows, err := tx.QueryContext(r.Context(),
		`SELECT media_url FROM media_manager WHERE user_id = $1 AND avatar = true`, uid,
	)
	if err == nil {
		for avatarRows.Next() {
			var mediaURL string
			if err := avatarRows.Scan(&mediaURL); err == nil {
				parts := strings.Split(mediaURL, "/")
				if len(parts) > 0 {
					filenames = append(filenames, parts[len(parts)-1])
				}
			}
		}
		avatarRows.Close()
	}

	// Step 3: Delete physical files from all three directories
	mediaDirs := []string{
		h.MediaDir + "/original_img",
		h.MediaDir + "/medium_img",
		h.MediaDir + "/thumb",
	}
	seen := make(map[string]bool)
	for _, fn := range filenames {
		if fn == "" || seen[fn] {
			continue
		}
		seen[fn] = true
		for _, dir := range mediaDirs {
			path := dir + "/" + fn
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				slog.Error("delete account: failed to remove file", "path", path, "error", err)
			}
		}
	}

	// Step 4: Soft-delete listings (clear responsable_id, set status deleted)
	_, err = tx.ExecContext(r.Context(), `UPDATE listings SET status = 'deleted', active = false, responsable_id = NULL WHERE responsable_id = $1`, uid)
	if err != nil {
		slog.Error("delete account update listings error", "error", err)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Fshirja e llogarisë dështoi.",
		})
		return
	}

	// Step 5: Delete media_manager records for this user
	_, err = tx.ExecContext(r.Context(), `DELETE FROM media_manager WHERE user_id = $1`, uid)
	if err != nil {
		slog.Error("delete account delete media_manager error", "error", err)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Fshirja e llogarisë dështoi.",
		})
		return
	}

	// Step 6: Delete the user (CASCADE handles credits, payments, notifications, favorites, etc.)
	_, err = tx.ExecContext(r.Context(), `DELETE FROM users WHERE id = $1`, uid)
	if err != nil {
		slog.Error("delete account delete user error", "error", err)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Fshirja e llogarisë dështoi.",
		})
		return
	}

	if err := tx.Commit(); err != nil {
		slog.Error("delete account commit error", "error", err)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Fshirja e llogarisë dështoi.",
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":  true,
		"message":  "Llogaria juaj është fshirë.",
		"redirect": "/auth/logout",
	})
}

// APISendPasswordOTP sends an OTP to the user's email for password change.
// POST /api/user/send-password-otp
func (h *DashboardHandler) APISendPasswordOTP(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
		return
	}

	uid := middleware.GetUserID(r)

	newPassword := r.FormValue("new_password")
	confirmPassword := r.FormValue("confirm_password")

	if newPassword == "" || confirmPassword == "" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "Të gjitha fushat janë të detyrueshme."})
		return
	}
	if len(newPassword) < 8 {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "Fjalëkalimi i ri duhet të ketë të paktën 8 karaktere."})
		return
	}
	if newPassword != confirmPassword {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "Fjalëkalimet e reja nuk përputhen."})
		return
	}

	// Hash the new password and store it temporarily
	hashedPassword, err := models.HashPassword(newPassword)
	if err != nil {
		slog.Error("send password otp hash error", "error", err)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "Ndërrimi i fjalëkalimit dështoi."})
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
	_, err = h.UserModel.DB.ExecContext(r.Context(),
		`UPDATE users SET password_change_otp = $1, password_change_otp_expires = $2, pending_password_hash = $3 WHERE id = $4`,
		otp, expires, hashedPassword, uid,
	)
	if err != nil {
		slog.Error("send password otp store error", "error", err)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "Dërgimi i kodit dështoi."})
		return
	}

	// Send OTP via email
	user, err := h.UserModel.FindByID(r.Context(), uid)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "Përdoruesi nuk u gjet."})
		return
	}

	if err := h.EmailService.SendEmailVerificationOTP(user.Email, otp); err != nil {
		slog.Error("send password otp email error", "error", err)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "Dërgimi i email-it dështoi."})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": "Kodi u dërgua në email-in tuaj.",
	})
}

// APIChangePasswordWithOTP verifies the OTP and saves the new password.
// POST /api/user/change-password-with-otp
func (h *DashboardHandler) APIChangePasswordWithOTP(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
		return
	}

	uid := middleware.GetUserID(r)

	otp := strings.TrimSpace(r.FormValue("otp"))
	otp = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, otp)

	if len(otp) != 6 {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "Shkruaj kodin 6-shifror."})
		return
	}

	// Fetch user to get stored OTP
	user, err := h.UserModel.FindByID(r.Context(), uid)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "Përdoruesi nuk u gjet."})
		return
	}

	// Check OTP
	if user.PasswordChangeOTP == nil || user.PasswordChangeOTPExpires == nil || user.PendingPasswordHash == nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "Nuk është dërguar asnjë kod. Kliko 'Dërgo kod' së pari."})
		return
	}

	if time.Now().After(*user.PasswordChangeOTPExpires) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "Kodi ka skaduar. Kërko një kod të ri."})
		return
	}

	if *user.PasswordChangeOTP != otp {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "Kodi është i gabuar."})
		return
	}

	// Save the pending password and clear OTP fields
	_, err = h.UserModel.DB.ExecContext(r.Context(),
		`UPDATE users SET password_hash = $1, password_change_otp = NULL, password_change_otp_expires = NULL, pending_password_hash = NULL WHERE id = $2`,
		*user.PendingPasswordHash, uid,
	)
	if err != nil {
		slog.Error("change password with otp update error", "error", err)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "Ndërrimi i fjalëkalimit dështoi."})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": "Fjalëkalimi u ndryshua me sukses.",
	})
}
