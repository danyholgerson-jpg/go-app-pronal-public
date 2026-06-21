package handlers

import (
	"bytes"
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
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/i18n"
	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
	"github.com/danyholgerson-jpg/pronal-go/internal/seo"
	"github.com/danyholgerson-jpg/pronal-go/internal/services"
)

// AgencyHandler holds dependencies for agency-related handlers.
type AgencyHandler struct {
	AgencyModel   *models.AgencyModel
	UserModel     *models.UserModel
	ListingModel  *models.ListingModel
	CreditService *services.CreditService
	TemplateDir   string
	MediaDir      string
}

// AgencyProfile renders the public agency profile page.
// GET /agency/{id}
func (h *AgencyHandler) AgencyProfile(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	// Support /agency/{id}-{slug}
	idPart := idStr
	if idx := strings.Index(idStr, "-"); idx > 0 {
		idPart = idStr[:idx]
	}
	id, err := strconv.Atoi(idPart)
	if err != nil {
		http.Error(w, TE(r, "invalidId"), http.StatusBadRequest)
		return
	}

	agency, err := h.AgencyModel.GetByID(r.Context(), id)
	if err != nil {
		if err == models.ErrNotFound {
			lang := middleware.GetLang(r)
			w.WriteHeader(http.StatusNotFound)
			h.renderTemplate(w, r, "agency_profile.html", map[string]interface{}{
				"Lang":            lang,
				"IsAuthenticated": middleware.IsAuthenticated(r),
				"UserID":          middleware.GetUserIDStr(r),
				"Error":           TE(r, "listingNotFound2"),
				"SEO": seo.BuildSEO("Page Not Found | PronaAL", "The requested agency could not be found.", "", "", "website", true),
			})
			return
		}
		slog.Error("get agency error", "error", err)
		http.Error(w, TE(r, "internalError"), http.StatusInternalServerError)
		return
	}

	// Get agency members (agents)
	members, err := h.getAgencyMembers(r.Context(), agency.ID)
	if err != nil {
		slog.Error("get agency members error", "error", err)
		members = []agencyMember{}
	}

	// Get agency listings
	listings, _, err := h.ListingModel.Search(r.Context(), map[string][]string{
		"agency_id": {strconv.Itoa(agency.ID)},
	}, 0, 50)
	if err != nil {
		slog.Error("get agency listings error", "error", err)
		listings = []models.Listing{}
	}

	// Build slug for agency
	expectedSlug := seo.Slug(agency.Name)
	if idx := strings.Index(idStr, "-"); idx > 0 {
		urlSlug := idStr[idx+1:]
		if urlSlug != expectedSlug {
			canonicalPath := "/agency/" + strconv.Itoa(agency.ID) + "-" + expectedSlug
			http.Redirect(w, r, canonicalPath, http.StatusMovedPermanently)
			return
		}
	} else {
		canonicalPath := "/agency/" + strconv.Itoa(agency.ID) + "-" + expectedSlug
		http.Redirect(w, r, canonicalPath, http.StatusMovedPermanently)
		return
	}

	lang := middleware.GetLang(r)
	canonical := "https://pronaal.com/agency/" + strconv.Itoa(agency.ID) + "-" + expectedSlug

	// Build SEO title/description
	seoTitle := agency.Name + " - Agjenci Imobiliare ne " + agency.City + " | PronaAL"
	seoDesc := "Shiko pronat e listuara nga " + agency.Name + ", agjenci imobiliare ne " + agency.City + "."

	// Use localized agency description
	switch lang {
	case "en":
		seoTitle = agency.Name + " - Real Estate Agency in " + agency.City + " | PronaAL"
		if agency.DescriptionEn != nil && *agency.DescriptionEn != "" {
			seoDesc = seo.StripHTML(*agency.DescriptionEn)
		}
	case "it":
		seoTitle = agency.Name + " - Agenzia Immobiliare a " + agency.City + " | PronaAL"
		if agency.DescriptionIt != nil && *agency.DescriptionIt != "" {
			seoDesc = seo.StripHTML(*agency.DescriptionIt)
		}
	default:
		if agency.DescriptionAl != nil && *agency.DescriptionAl != "" {
			seoDesc = seo.StripHTML(*agency.DescriptionAl)
		}
	}

	data := map[string]interface{}{
		"Lang":            lang,
		"IsAuthenticated": middleware.IsAuthenticated(r),
		"UserID":          middleware.GetUserIDStr(r),
		"Agency":          agency,
		"Members":         members,
		"Listings":        listings,
		"SEO": seo.BuildSEO(seoTitle, seoDesc, canonical, "", "website", false),
		"HrefLangSQ": canonical,
		"HrefLangEN": canonical,
		"HrefLangIT": canonical,
	}

	h.renderTemplate(w, r, "agency_profile.html", data)
}

// AgentProfile renders the public agent profile page.
// GET /agent/{id}
func (h *AgencyHandler) AgentProfile(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	// Support /agent/{id}-{slug}
	idPart := idStr
	if idx := strings.Index(idStr, "-"); idx > 0 {
		idPart = idStr[:idx]
	}
	id, err := strconv.Atoi(idPart)
	if err != nil {
		http.Error(w, "Invalid agent ID", http.StatusBadRequest)
		return
	}

	user, err := h.UserModel.FindByID(r.Context(), id)
	if err != nil {
		if err == models.ErrNotFound {
			lang := middleware.GetLang(r)
			w.WriteHeader(http.StatusNotFound)
			h.renderTemplate(w, r, "agent_profile.html", map[string]interface{}{
				"Lang":            lang,
				"IsAuthenticated": middleware.IsAuthenticated(r),
				"UserID":          middleware.GetUserIDStr(r),
				"Error":           "Agent not found",
				"SEO": seo.BuildSEO("Page Not Found | PronaAL", "The requested agent could not be found.", "", "", "website", true),
			})
			return
		}
		slog.Error("get agent error", "error", err)
		http.Error(w, TE(r, "internalError"), http.StatusInternalServerError)
		return
	}

	// Get agent's listings
	listings, total, err := h.ListingModel.Search(r.Context(), map[string][]string{
		"responsable_id": {strconv.Itoa(user.ID)},
	}, 0, 50)
	if err != nil {
		slog.Error("get agent listings error", "error", err)
		listings = []models.Listing{}
		total = 0
	}

	// Build slug for agent
	agentName := user.FirstName + " " + user.LastName
	expectedSlug := seo.Slug(agentName)
	if idx := strings.Index(idStr, "-"); idx > 0 {
		urlSlug := idStr[idx+1:]
		if urlSlug != expectedSlug {
			canonicalPath := "/agent/" + strconv.Itoa(user.ID) + "-" + expectedSlug
			http.Redirect(w, r, canonicalPath, http.StatusMovedPermanently)
			return
		}
	} else {
		canonicalPath := "/agent/" + strconv.Itoa(user.ID) + "-" + expectedSlug
		http.Redirect(w, r, canonicalPath, http.StatusMovedPermanently)
		return
	}

	lang := middleware.GetLang(r)
	canonical := "https://pronaal.com/agent/" + strconv.Itoa(user.ID) + "-" + expectedSlug

	seoTitle := agentName + " - Agjent Imobiliar | PronaAL"
	seoDesc := "Pronat e listuara nga " + agentName + "."

	data := map[string]interface{}{
		"Lang":            lang,
		"IsAuthenticated": middleware.IsAuthenticated(r),
		"UserID":          middleware.GetUserIDStr(r),
		"Agent":           user,
		"Listings":        listings,
		"TotalListings":   total,
		"SEO": seo.BuildSEO(seoTitle, seoDesc, canonical, "", "website", false),
		"HrefLangSQ": canonical,
		"HrefLangEN": canonical,
		"HrefLangIT": canonical,
	}

	h.renderTemplate(w, r, "agent_profile.html", data)
}

// agencyMember holds basic info about an agency member.
type agencyMember struct {
	ID        int    `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Email     string `json:"email"`
	Avatar    string `json:"avatar,omitempty"`
}

// getAgencyMembers retrieves active members of an agency via group_members and groups tables.
func (h *AgencyHandler) getAgencyMembers(ctx context.Context, agencyID int) ([]agencyMember, error) {
	rows, err := h.UserModel.DB.QueryContext(ctx,
		`SELECT u.id, u.first_name, u.last_name, u.email, COALESCE(u.avatar_link, '') as avatar
		 FROM users u
		 JOIN group_members gm ON gm.user_id = u.id
		 JOIN "groups" g ON g.id = gm.group_id
		 WHERE g.agency_id = $1 AND gm.status = 'active' AND u.active = true
		 ORDER BY u.first_name ASC`,
		agencyID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var members []agencyMember
	for rows.Next() {
		var m agencyMember
		if err := rows.Scan(&m.ID, &m.FirstName, &m.LastName, &m.Email, &m.Avatar); err != nil {
			return nil, err
		}
		members = append(members, m)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if members == nil {
		members = []agencyMember{}
	}
	return members, nil
}

// APICreateAgency handles POST /api/agency/create (JSON body).
func (h *AgencyHandler) APICreateAgency(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	var input struct {
		Name          string   `json:"name"`
		Email         string   `json:"email"`
		Phone         *string  `json:"phone,omitempty"`
		Description   *string  `json:"description,omitempty"`    // → description_al (Albanian)
		DescriptionEn *string  `json:"description_en,omitempty"` // → description_en
		DescriptionIt *string  `json:"description_it,omitempty"` // → description_it
		Website       *string  `json:"website,omitempty"`
		Address       *string  `json:"address,omitempty"`
		City          *string  `json:"city,omitempty"`
		County        *string  `json:"county,omitempty"`
		Lat           *float64 `json:"lat,omitempty"`
		Lng           *float64 `json:"lng,omitempty"`
		Facebook      *string  `json:"facebook,omitempty"`
		Instagram     *string  `json:"instagram,omitempty"`
		Twitter       *string  `json:"twitter,omitempty"`
		Linkedin      *string  `json:"linkedin,omitempty"`
		Youtube       *string  `json:"youtube,omitempty"`
		Tiktok        *string  `json:"tiktok,omitempty"`
		Whatsapp      *string  `json:"whatsapp,omitempty"`
		YearCreated   *int     `json:"year_created,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, TE(r, "badRequest"), http.StatusBadRequest)
		return
	}

	if input.Name == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "agencyNameRequired")})
		return
	}

	// Validate location (required, like PHP app)
	if input.Lat == nil || input.Lng == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "placeLocationOnMap")})
		return
	}
	if *input.Lat < -90 || *input.Lat > 90 || *input.Lng < -180 || *input.Lng > 180 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "invalidCoordinates")})
		return
	}

	// Get current user ID
	uid := middleware.GetUserID(r)

	agency := &models.Agency{
		Name:            input.Name,
		Email:           input.Email,
		Phone:           input.Phone,
		Address:         "",
		City:            "",
		County:          "",
		IsActive:        true,
		AgencyManagerID: &uid,
	}

	if input.Description != nil {
		agency.DescriptionAl = input.Description
	}
	if input.DescriptionEn != nil {
		agency.DescriptionEn = input.DescriptionEn
	}
	if input.DescriptionIt != nil {
		agency.DescriptionIt = input.DescriptionIt
	}
	if input.Website != nil {
		agency.Website = input.Website
	}
	if input.Address != nil {
		agency.Address = *input.Address
	}
	if input.City != nil {
		agency.City = *input.City
	}
	if input.County != nil {
		agency.County = *input.County
	}
	if input.Lat != nil {
		agency.Lat = input.Lat
	}
	if input.Lng != nil {
		agency.Lng = input.Lng
	}
	if input.Facebook != nil {
		agency.Facebook = input.Facebook
	}
	if input.Instagram != nil {
		agency.Instagram = input.Instagram
	}
	if input.Twitter != nil {
		agency.Twitter = input.Twitter
	}
	if input.Linkedin != nil {
		agency.Linkedin = input.Linkedin
	}
	if input.Youtube != nil {
		agency.Youtube = input.Youtube
	}
	if input.Tiktok != nil {
		agency.Tiktok = input.Tiktok
	}
	if input.Whatsapp != nil {
		agency.Whatsapp = input.Whatsapp
	}
	if input.YearCreated != nil {
		agency.YearCreated = input.YearCreated
	}

	id, err := h.AgencyModel.Create(r.Context(), agency)
	if err != nil {
		slog.Error("create agency error", "error", err)
		http.Error(w, TE(r, "creationError"), http.StatusInternalServerError)
		return
	}

	// Create the agency's main group
	var groupID int
	err = h.UserModel.DB.QueryRowContext(r.Context(),
		`INSERT INTO "groups" (name, is_agency, agency_id, group_manager_id, status, active)
		 VALUES ($1, true, $2, $3, 'active', true)
		 RETURNING id`,
		input.Name+" Group", id, uid,
	).Scan(&groupID)
	if err != nil {
		slog.Error("create agency group error", "error", err)
		// agency was created, but group failed — still return success
	} else {
		// Add creator as active member
		_, _ = h.UserModel.DB.ExecContext(r.Context(),
			`INSERT INTO group_members (group_id, user_id, group_name, user_name, status)
			 VALUES ($1, $2, $3, $4, 'active')`,
			groupID, uid, input.Name+" Group", input.Name, // user_name = agency name as default
		)
	}

	// Grant 1000 initial credits to the new agency
	if h.CreditService != nil {
		initialCredits := 1000
		if addErr := h.CreditService.AddCredits(&uid, &id, initialCredits, "new_account_agency", nil); addErr != nil {
			slog.Error("create agency: grant credits error", "error", addErr)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":  true,
		"id":       id,
		"group_id": groupID,
		"message":  TE(r, "agencyCreated"),
	})
}

// APIAgencyProfileJSON handles GET /api/agency/{id} returning JSON for the dashboard profile.
func (h *AgencyHandler) APIAgencyProfileJSON(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, TE(r, "invalidId"), http.StatusBadRequest)
		return
	}

	agency, err := h.AgencyModel.GetByID(r.Context(), id)
	if err != nil {
		if err == models.ErrNotFound {
			http.Error(w, TE(r, "listingNotFound2"), http.StatusNotFound)
			return
		}
		slog.Error("get agency error", "error", err)
		http.Error(w, TE(r, "internalError"), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(agency)
}

// APIAgencyUploadLogo handles POST /api/agency/{id}/logo for uploading agency logo.
func (h *AgencyHandler) APIAgencyUploadLogo(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	idStr := r.PathValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, TE(r, "invalidId"), http.StatusBadRequest)
		return
	}

	// Verify user is the manager
	uid := middleware.GetUserID(r)
	agency, err := h.AgencyModel.GetByID(r.Context(), id)
	if err != nil {
		http.Error(w, TE(r, "listingNotFound2"), http.StatusNotFound)
		return
	}
	if agency.AgencyManagerID == nil || *agency.AgencyManagerID != uid {
		http.Error(w, "Only agency manager can upload logo", http.StatusForbidden)
		return
	}

	// Parse multipart form
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		http.Error(w, "Failed to parse form", http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("logo")
	if err != nil {
		http.Error(w, "No logo file provided", http.StatusBadRequest)
		return
	}
	defer file.Close()

	// Validate MIME type
	contentType := header.Header.Get("Content-Type")
	if contentType != "image/jpeg" && contentType != "image/png" && contentType != "image/gif" {
		http.Error(w, "Only JPG, PNG, GIF allowed", http.StatusBadRequest)
		return
	}

	// Generate filename
	ext := ".jpg"
	if contentType == "image/png" {
		ext = ".png"
	}
	if contentType == "image/gif" {
		ext = ".gif"
	}

	timestamp := time.Now().UnixMilli()
	filename := fmt.Sprintf("%d_%x_agency_logo%s", timestamp, time.Now().UnixNano(), ext)

	// Ensure media directories exist
	mediaDir := h.MediaDir
	shard := imageShardPath()
	os.MkdirAll(mediaDir+"/original_img/"+shard, 0755)
	os.MkdirAll(mediaDir+"/medium_img/"+shard, 0755)
	os.MkdirAll(mediaDir+"/thumb/"+shard, 0755)

	// Save original
	origPath := mediaDir + "/original_img/" + shard + filename
	dst, err := os.Create(origPath)
	if err != nil {
		slog.Error("create logo file error", "error", err)
		http.Error(w, TE(r, "saveError"), http.StatusInternalServerError)
		return
	}
	defer dst.Close()

	if _, err := io.Copy(dst, file); err != nil {
		slog.Error("copy logo file error", "error", err)
		http.Error(w, TE(r, "saveError"), http.StatusInternalServerError)
		return
	}

	// Create medium (1000px)
	medPath := mediaDir + "/medium_img/" + shard + filename
	if err := resizeAndSave(origPath, medPath, 1000); err != nil {
		copyFile(origPath, medPath)
	}

	// Create thumb (500px)
	thumbPath := mediaDir + "/thumb/" + shard + filename
	if err := resizeAndSave(origPath, thumbPath, 500); err != nil {
		copyFile(origPath, thumbPath)
	}

	imagePath := "media/img/original_img/" + shard + filename

	// Mark old agency logo records in media_manager as to_be_deleted
	h.UserModel.DB.ExecContext(r.Context(),
		`UPDATE media_manager SET status = 'to_be_deleted' WHERE agency_id = $1 AND avatar = true`,  /* ref: migration 014_fix_status_check_constraints */
		id,
	)

	// Delete old logo files from disk
	oldRows, oldErr := h.UserModel.DB.QueryContext(r.Context(),
		`SELECT media_url FROM media_manager WHERE agency_id = $1 AND avatar = true AND status = 'to_be_deleted'`,
		id,
	)
	if oldErr == nil {
		for oldRows.Next() {
			var oldURL string
			oldRows.Scan(&oldURL)
			if oldURL != "" {
				parts := strings.Split(oldURL, "/")
				if len(parts) > 0 {
					oldFn := parts[len(parts)-1]
					for _, dir := range []string{mediaDir + "/original_img/", mediaDir + "/medium_img/", mediaDir + "/thumb/"} {
						// Try with and without shard
						os.Remove(dir + oldFn)
						if shard != "" {
							os.Remove(dir + shard + oldFn)
						}
					}
				}
			}
		}
		oldRows.Close()
	}

	// Insert new logo into media_manager with to_audit=true
	h.UserModel.DB.ExecContext(r.Context(),
		`INSERT INTO media_manager (media_url, agency_id, avatar, to_audit) VALUES ($1, $2, true, true)`,
		imagePath, id,
	)

	// Update agency record
	_, err = h.UserModel.DB.ExecContext(r.Context(),
		`UPDATE agencies SET agency_profile_image_id = $1, updated_at = NOW() WHERE id = $2`,
		imagePath, id,
	)
	if err != nil {
		slog.Error("update agency logo error", "error", err)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":      "success",
		"avatar_link": imagePath,
	})
}

// APIAgencySuggestText handles POST /api/agency/suggest-text
// Uses DeepSeek to improve Albanian agency description.
func (h *AgencyHandler) APIAgencySuggestText(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	var input struct {
		Name        string `json:"name"`
		City        string `json:"city"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, TE(r, "badRequest"), http.StatusBadRequest)
		return
	}
	if input.Description == "" {
		http.Error(w, TE(r, "writeDescriptionFirst"), http.StatusBadRequest)
		return
	}
	if len([]rune(input.Description)) > 4000 {
		http.Error(w, "Text is too long", http.StatusBadRequest)
		return
	}

	// Build context string with agency name and city if provided
	contextStr := "Original description:\n" + input.Description
	if input.Name != "" {
		contextStr = "Agency name: " + input.Name + "\n" + contextStr
	}
	if input.City != "" {
		contextStr = "City/Location: " + input.City + "\n" + contextStr
	}

	systemPrompt := "You are an expert real estate marketing copywriter, fluent in Albanian. " +
		"The user provides a brief DESCRIPTION of a REAL ESTATE AGENCY (the company/agency itself), along with its name and city. " +
		"This is NOT a property listing — it is the \"About Us\" or company profile of an agency. " +
		"The original text may be very short (just one sentence), contain grammar or spelling mistakes, and be poorly structured. " +
		"Your job is to EXPAND it into a full, professional agency profile in Albanian that reads like it was written by an experienced marketing professional. " +
		"Write 3-6 paragraphs covering:\n" +
		"- Opening: Who the agency is (use the agency name naturally), where they are located (use the city), and their mission/promise to clients.\n" +
		"- Experience & expertise: Years in business, types of properties handled (residential, commercial, land, luxury, etc.), areas/regions they serve.\n" +
		"- Services offered: Buying assistance, selling/listing, renting, property management, legal support, appraisal, investment consulting — describe what they help clients with.\n" +
		"- Values & what makes them different: Local market knowledge, personalized service, transparency, trust, modern approach, multilingual team, etc.\n" +
		"- Closing / invitation: Warm invitation to get in touch, visit their office, or browse their listings.\n" +
		"HOW TO EXPAND:\n" +
		"- If the user says they have 10 years experience, expand with: what that experience means, what types of properties they've handled, why it matters to clients.\n" +
		"- If the user gives just the agency name and city, create a professional profile describing a typical real estate agency in that city.\n" +
		"- ADD reasonable, professional details that a real real estate agency would have. Do NOT make wild claims (like 'award-winning' or 'biggest in the country' if not stated), but DO add standard agency services, typical values, and relevant details.\n" +
		"FORMATTING: Use proper paragraph breaks (blank line between paragraphs). Each paragraph should be 2-4 sentences. Natural, flowing, professional Albanian — warm but not overly formal.\n" +
		"CRITICAL:\n" +
		"- Keep the same language (Albanian) throughout.\n" +
		"- The result MUST be substantially longer and more detailed than the input.\n" +
		"- If the agency name was provided, use it naturally in the text (e.g., 'Nova Shpk ofron shërbime...').\n" +
		"- If the city was provided, mention it naturally.\n" +
		"- Do NOT add emojis or symbols.\n" +
		"IMPORTANT: Reply ONLY with a valid JSON object with exactly one key: \"improved_description\" (string). Escape newlines as \\n. No other text before or after the JSON."

	userPrompt := "The user wrote this short text about their real estate agency. Expand it into a full, professional 3-6 paragraph agency profile in Albanian. Add appropriate details about services, expertise, values, and a closing invitation. Make it sound like a real, established agency.\n\n" +
		contextStr + "\n\n" +
		"Remember: write 3-6 paragraphs in Albanian. Expand with reasonable professional details. Respond only with JSON: {\"improved_description\": \"...\"} (use \\n for new lines inside the string)."

	suggested, err := h.callDeepSeek([]map[string]string{
		{"role": "system", "content": systemPrompt},
		{"role": "user", "content": userPrompt},
	})
	if err != nil {
		slog.Error("DeepSeek suggest error", "error", err)
		http.Error(w, "Could not get a suggestion right now", http.StatusInternalServerError)
		return
	}

	// Fix potential malformed \u escapes that Go JSON can't handle
	cleaned := suggested
	if strings.Contains(cleaned, `\u`) {
		re := regexp.MustCompile(`\\u[0-9a-fA-F]{0,3}[^0-9a-fA-F"\\]`)
		cleaned = re.ReplaceAllString(cleaned, "\\u00f1")
	}

	var result struct {
		ImprovedDescription string `json:"improved_description"`
	}
	if err := json.Unmarshal([]byte(cleaned), &result); err != nil {
		slog.Error("parse suggest result error", "error", err, "raw", suggested)
		http.Error(w, "Could not parse suggestion response", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":      "success",
		"description": result.ImprovedDescription,
	})
}

// APIAgencyTranslateText handles POST /api/agency/translate-text
// Uses DeepSeek to translate Albanian agency description into English and Italian.
func (h *AgencyHandler) APIAgencyTranslateText(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	var input struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, TE(r, "badRequest"), http.StatusBadRequest)
		return
	}
	if input.Title == "" && input.Description == "" {
		http.Error(w, "title and/or description is required", http.StatusBadRequest)
		return
	}
	totalLen := len([]rune(input.Title)) + len([]rune(input.Description))
	if totalLen > 8000 {
		http.Error(w, "Text is too long", http.StatusBadRequest)
		return
	}

	translated, err := h.callDeepSeek([]map[string]string{
		{"role": "system", "content": "You are a precise translator for real estate listings. " +
			"The user provides the TITLE and DESCRIPTION of a property listing in Albanian. " +
			"Your job is to translate them into clear, natural English and into Italian, preserving the meaning but NOT adding new information. " +
			"Do NOT try to rewrite or improve marketing style; just provide good, faithful translations. " +
			"IMPORTANT: Reply ONLY with a valid JSON object with exactly these keys: \"title_english\", \"description_english\", \"title_italian\", \"description_italian\" (all strings). Do not include any other text before or after the JSON. Preserve line breaks in descriptions (use \\n in the JSON string)."},
		{"role": "user", "content": "Translate the following Albanian listing into English and into Italian.\n\nTitle (Albanian):\n" + input.Title + "\n\nDescription (Albanian):\n" + input.Description + "\n\nRemember: respond only with JSON: {\"title_english\": \"...\", \"description_english\": \"...\", \"title_italian\": \"...\", \"description_italian\": \"...\"}"},
	})
	if err != nil {
		slog.Error("DeepSeek translate error", "error", err)
		http.Error(w, "Translation could not be retrieved", http.StatusInternalServerError)
		return
	}

	// The AI returns the raw JSON, we need to parse it
	// Fix potential malformed \u escapes that Go JSON can't handle
	cleaned := translated
	if strings.Contains(cleaned, `\u`) {
		// Remove invalid \u sequences (backslash-u not followed by 4 hex digits)
		re := regexp.MustCompile(`\\u[0-9a-fA-F]{0,3}[^0-9a-fA-F"\\]`)
		cleaned = re.ReplaceAllString(cleaned, "\\u00f1")
	}
	var result struct {
		TitleEnglish       string `json:"title_english"`
		DescriptionEnglish string `json:"description_english"`
		TitleItalian       string `json:"title_italian"`
		DescriptionItalian string `json:"description_italian"`
	}
	if err := json.Unmarshal([]byte(cleaned), &result); err != nil {
		slog.Error("parse translate result error", "error", err, "raw", translated)
		http.Error(w, "Could not parse translation response", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":              "success",
		"title_english":       result.TitleEnglish,
		"description_english": result.DescriptionEnglish,
		"title_italian":       result.TitleItalian,
		"description_italian": result.DescriptionItalian,
	})
}

// callDeepSeek sends a chat request to DeepSeek and returns the parsed content string.
// The AI is expected to return JSON with a content field; we extract the message content.
func (h *AgencyHandler) callDeepSeek(messages []map[string]string) (string, error) {
	apiKey := os.Getenv("DEEPSEEK_API_KEY")
	if apiKey == "" {
		return "", fmt.Errorf("DEEPSEEK_API_KEY not configured")
	}

	endpoint := "https://api.deepseek.com/chat/completions"

	type chatMsg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	payload := map[string]interface{}{
		"model": "deepseek-chat",
	}
	var msgs []chatMsg
	for _, m := range messages {
		msgs = append(msgs, chatMsg{Role: m["role"], Content: m["content"]})
	}
	payload["messages"] = msgs
	payload["max_tokens"] = 1024

	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal payload: %w", err)
	}

	req, err := http.NewRequest("POST", endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("API error %d: %s", resp.StatusCode, string(respBody))
	}

	var apiResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}
	if len(apiResp.Choices) == 0 {
		return "", fmt.Errorf("no choices in response")
	}

	content := strings.TrimSpace(apiResp.Choices[0].Message.Content)
	// Try to extract JSON from the response (AI sometimes wraps in markdown)
	if idx := strings.Index(content, "{"); idx >= 0 {
		if end := strings.LastIndex(content, "}"); end > idx {
			content = content[idx : end+1]
		}
	}
	return content, nil
}

// APIUpdateAgency handles PUT /api/agency/{id} (JSON body).
func (h *AgencyHandler) APIUpdateAgency(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	idStr := r.PathValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, TE(r, "invalidId"), http.StatusBadRequest)
		return
	}

	// Verify agency exists and user is the manager
	uid := middleware.GetUserID(r)
	agency, err := h.AgencyModel.GetByID(r.Context(), id)
	if err != nil {
		if err == models.ErrNotFound {
			http.Error(w, TE(r, "listingNotFound2"), http.StatusNotFound)
			return
		}
		slog.Error("get agency error", "error", err)
		http.Error(w, TE(r, "internalError"), http.StatusInternalServerError)
		return
	}
	if agency.AgencyManagerID == nil || *agency.AgencyManagerID != uid {
		http.Error(w, TE(r, "notAgencyPermission"), http.StatusForbidden)
		return
	}

	var input struct {
		Name          *string  `json:"name,omitempty"`
		Slug          *string  `json:"slug,omitempty"`
		Email         *string  `json:"email,omitempty"`
		Phone         *string  `json:"phone,omitempty"`
		Description   *string  `json:"description,omitempty"` // → description_al
		DescriptionEn *string  `json:"description_en,omitempty"`
		DescriptionIt *string  `json:"description_it,omitempty"`
		Website       *string  `json:"website,omitempty"`
		Address       *string  `json:"address,omitempty"`
		City          *string  `json:"city,omitempty"`
		County        *string  `json:"county,omitempty"`
		Lat           *float64 `json:"lat,omitempty"`
		Lng           *float64 `json:"lng,omitempty"`
		Facebook      *string  `json:"facebook,omitempty"`
		Instagram     *string  `json:"instagram,omitempty"`
		Twitter       *string  `json:"twitter,omitempty"`
		Linkedin      *string  `json:"linkedin,omitempty"`
		Youtube       *string  `json:"youtube,omitempty"`
		Tiktok        *string  `json:"tiktok,omitempty"`
		Whatsapp      *string  `json:"whatsapp,omitempty"`
		Active        *bool    `json:"active,omitempty"`
		Logo          *string  `json:"logo,omitempty"`
		YearCreated   *int     `json:"year_created,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, TE(r, "badRequest"), http.StatusBadRequest)
		return
	}

	// Build dynamic UPDATE
	setClauses := []string{}
	args := []interface{}{}
	argIdx := 1

	addField := func(col string, val interface{}) {
		setClauses = append(setClauses, fmt.Sprintf("%s = $%d", col, argIdx))
		args = append(args, val)
		argIdx++
	}

	if input.Name != nil {
		addField("name", *input.Name)
	}
	if input.Email != nil {
		addField("email", *input.Email)
	}
	if input.Phone != nil {
		addField("phone", *input.Phone)
	}
	if input.Website != nil {
		addField("website", *input.Website)
	}
	if input.Address != nil {
		addField("address", *input.Address)
	}
	if input.City != nil {
		addField("city", *input.City)
	}
	if input.County != nil {
		addField("county", *input.County)
	}
	if input.Lat != nil {
		addField("lat", *input.Lat)
	}
	if input.Lng != nil {
		addField("lng", *input.Lng)
	}
	if input.Facebook != nil {
		if *input.Facebook == "" {
			addField("facebook", nil)
		} else {
			addField("facebook", *input.Facebook)
		}
	}
	if input.Instagram != nil {
		if *input.Instagram == "" {
			addField("instagram", nil)
		} else {
			addField("instagram", *input.Instagram)
		}
	}
	if input.Twitter != nil {
		if *input.Twitter == "" {
			addField("twitter", nil)
		} else {
			addField("twitter", *input.Twitter)
		}
	}
	if input.Linkedin != nil {
		if *input.Linkedin == "" {
			addField("linkedin", nil)
		} else {
			addField("linkedin", *input.Linkedin)
		}
	}
	if input.Active != nil {
		addField("is_active", *input.Active)
	}
	if input.Logo != nil {
		addField("agency_profile_image_id", *input.Logo)
	}
	// Description (Albanian) maps to description_al
	if input.Description != nil {
		addField("description_al", *input.Description)
	}
	if input.DescriptionEn != nil {
		addField("description_en", *input.DescriptionEn)
	}
	if input.DescriptionIt != nil {
		addField("description_it", *input.DescriptionIt)
	}
	if input.Youtube != nil {
		if *input.Youtube == "" {
			addField("youtube", nil)
		} else {
			addField("youtube", *input.Youtube)
		}
	}
	if input.Tiktok != nil {
		if *input.Tiktok == "" {
			addField("tiktok", nil)
		} else {
			addField("tiktok", *input.Tiktok)
		}
	}
	if input.Whatsapp != nil {
		if *input.Whatsapp == "" {
			addField("whatsapp", nil)
		} else {
			addField("whatsapp", *input.Whatsapp)
		}
	}
	if input.YearCreated != nil {
		addField("year_created", *input.YearCreated)
	}

	if len(setClauses) == 0 {
		http.Error(w, TE(r, "noData"), http.StatusBadRequest)
		return
	}

	setClauses = append(setClauses, "updated_at = NOW()")
	args = append(args, id)

	query := fmt.Sprintf("UPDATE agencies SET %s WHERE id = $%d",
		strings.Join(setClauses, ", "), argIdx)

	_, err = h.UserModel.DB.ExecContext(r.Context(), query, args...)
	if err != nil {
		slog.Error("update agency error", "error", err)
		http.Error(w, TE(r, "saveError"), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": TE(r, "profileUpdateSuccess"),
	})
}

// APIListAgencies handles GET /api/agencies.
func (h *AgencyHandler) APIListAgencies(w http.ResponseWriter, r *http.Request) {
	agencies, err := h.AgencyModel.List(r.Context())
	if err != nil {
		slog.Error("list agencies error", "error", err)
		http.Error(w, TE(r, "internalError"), http.StatusInternalServerError)
		return
	}

	// If authenticated, enrich with user membership status
	type agencyWithStatus struct {
		models.Agency
		UserStatus *string `json:"user_status,omitempty"`
	}

	result := struct {
		Success           bool               `json:"success"`
		Agencies          []agencyWithStatus `json:"agencies"`
		HasPendingRequest bool               `json:"has_pending_request"`
		HasMore           bool               `json:"has_more"`
		Total             int                `json:"total"`
	}{Success: true}

	uid := middleware.GetUserID(r)
	hasPending := false

	// Check if user has any pending request
	if uid > 0 {
		h.UserModel.DB.QueryRowContext(r.Context(),
			`SELECT 1 FROM group_members WHERE user_id = $1 AND status = 'pending' LIMIT 1`,
			uid,
		).Scan(&hasPending) // scans into hasPending — 0 rows = false, 1+ rows = true

		for _, a := range agencies {
			item := agencyWithStatus{Agency: a}
			if uid > 0 && a.ID > 0 {
				var status sql.NullString
				h.UserModel.DB.QueryRowContext(r.Context(),
					`SELECT status FROM group_members gm
					 JOIN "groups" g ON g.id = gm.group_id
					 WHERE gm.user_id = $1 AND g.agency_id = $2 AND g.is_agency = true
					 LIMIT 1`,
					uid, a.ID,
				).Scan(&status)
				if status.Valid {
					item.UserStatus = &status.String
				}
			}
			result.Agencies = append(result.Agencies, item)
		}
	} else {
		for _, a := range agencies {
			result.Agencies = append(result.Agencies, agencyWithStatus{Agency: a})
		}
	}

	result.Total = len(agencies)
	result.HasPendingRequest = hasPending

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

// APIAgencySearch searches agencies by name for the request-agency autocomplete.
// GET /api/agency/search?q=...
// Only shows results if the user is not already a member and has no pending request.
func (h *AgencyHandler) APIAgencySearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) < 3 {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "agencies": []interface{}{}})
		return
	}

	uid := middleware.GetUserID(r)
	if uid > 0 {
		// Check if user is already an active member of any agency
		var existing int
		err := h.UserModel.DB.QueryRowContext(r.Context(),
			`SELECT 1 FROM group_members gm
			 JOIN "groups" g ON g.id = gm.group_id
			 WHERE gm.user_id = $1 AND g.is_agency = true
			 AND (gm.status = 'active' OR gm.status IS NULL)
			 LIMIT 1`, uid,
		).Scan(&existing)
		if err == nil {
			// User is already a member — show no results
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "agencies": []interface{}{}, "reason": TE(r, "alreadyAgencyMember")})
			return
		}

		// Check if user has any pending request
		err = h.UserModel.DB.QueryRowContext(r.Context(),
			`SELECT 1 FROM group_members gm
			 JOIN "groups" g ON g.id = gm.group_id
			 WHERE gm.user_id = $1 AND g.is_agency = true AND gm.status = 'pending'
			 LIMIT 1`, uid,
		).Scan(&existing)
		if err == nil {
			// User already has a pending request — show no results
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "agencies": []interface{}{}, "reason": TE(r, "pendingRequestExists")})
			return
		}
	}

	agencies, err := h.AgencyModel.Search(r.Context(), q, 5)
	if err != nil {
		slog.Error("agency search error", "error", err)
		http.Error(w, TE(r, "internalError"), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":  true,
		"agencies": agencies,
	})
}

// APIAgencyMembers returns all members of an agency with their status.
// GET /api/agency/{id}/members
func (h *AgencyHandler) APIAgencyMembers(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	idStr := r.PathValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, TE(r, "invalidId"), http.StatusBadRequest)
		return
	}

	rows, err := h.UserModel.DB.QueryContext(r.Context(),
		`SELECT u.id, u.first_name, u.last_name, u.email, COALESCE(u.avatar_link, '') as avatar,
		        gm.status, gm.group_id,
		        (a.agency_manager_id = u.id) as is_manager
		 FROM users u
		 JOIN group_members gm ON gm.user_id = u.id
		 JOIN "groups" g ON g.id = gm.group_id
		 JOIN agencies a ON a.id = g.agency_id
		 WHERE g.agency_id = $1
		 ORDER BY is_manager DESC, gm.status ASC, u.first_name ASC`,
		id,
	)
	if err != nil {
		slog.Error("get agency members error", "error", err)
		http.Error(w, TE(r, "internalError"), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type member struct {
		ID        int    `json:"id"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Email     string `json:"email"`
		Avatar    string `json:"avatar"`
		Status    string `json:"status"`
		GroupID   int    `json:"group_id"`
		IsManager bool   `json:"is_manager"`
	}
	var members []member
	for rows.Next() {
		var m member
		if err := rows.Scan(&m.ID, &m.FirstName, &m.LastName, &m.Email, &m.Avatar, &m.Status, &m.GroupID, &m.IsManager); err != nil {
			slog.Error("scan member error", "error", err)
			continue
		}
		members = append(members, m)
	}
	if members == nil {
		members = []member{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(members)
}

// APIInviteMember invites a user to join an agency by email.
// POST /api/agency/{id}/invite
func (h *AgencyHandler) APIInviteMember(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	agencyIDStr := r.PathValue("id")
	agencyID, err := strconv.Atoi(agencyIDStr)
	if err != nil {
		http.Error(w, TE(r, "invalidId"), http.StatusBadRequest)
		return
	}

	// Verify caller is the agency manager
	uid := middleware.GetUserID(r)
	agency2, err := h.AgencyModel.GetByID(r.Context(), agencyID)
	if err != nil {
		http.Error(w, TE(r, "listingNotFound2"), http.StatusNotFound)
		return
	}
	if agency2.AgencyManagerID == nil || *agency2.AgencyManagerID != uid {
		http.Error(w, TE(r, "notAgencyPermission"), http.StatusForbidden)
		return
	}

	var input struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, TE(r, "badRequest"), http.StatusBadRequest)
		return
	}
	if input.Email == "" {
		http.Error(w, TE(r, "allFieldsRequired"), http.StatusBadRequest)
		return
	}

	// Find user by email
	user, err := h.UserModel.FindByEmail(r.Context(), input.Email)
	if err != nil {
		http.Error(w, TE(r, "userNotFound"), http.StatusNotFound)
		return
	}

	// Find the agency's main group
	var groupID int
	var groupName string
	err = h.UserModel.DB.QueryRowContext(r.Context(),
		`SELECT id, name FROM "groups" WHERE agency_id = $1 AND is_agency = true LIMIT 1`,
		agencyID,
	).Scan(&groupID, &groupName)
	if err != nil {
		http.Error(w, TE(r, "listingNotFound2"), http.StatusNotFound)
		return
	}

	// Check if already a member
	var exists int
	err = h.UserModel.DB.QueryRowContext(r.Context(),
		`SELECT 1 FROM group_members WHERE group_id = $1 AND user_id = $2 LIMIT 1`,
		groupID, user.ID,
	).Scan(&exists)
	if err == nil {
		http.Error(w, TE(r, "alreadyAgencyMember"), http.StatusConflict)
		return
	}

	// Insert as pending member
	_, err = h.UserModel.DB.ExecContext(r.Context(),
		`INSERT INTO group_members (group_id, user_id, group_name, user_name, status)
		 VALUES ($1, $2, $3, $4, 'pending')`,
		groupID, user.ID, groupName, user.FirstName+" "+user.LastName,
	)
	if err != nil {
		slog.Error("invite member error", "error", err)
		http.Error(w, TE(r, "genericError"), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": TE(r, "messageSent"),
	})
}

// APIRemoveMember removes a member from an agency.
// DELETE /api/agency/{id}/members/{userId}
func (h *AgencyHandler) APIRemoveMember(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	agencyIDStr := r.PathValue("id")
	agencyID, err := strconv.Atoi(agencyIDStr)
	if err != nil {
		http.Error(w, TE(r, "invalidId"), http.StatusBadRequest)
		return
	}

	userIDStr := r.PathValue("userId")
	userID, err := strconv.Atoi(userIDStr)
	if err != nil {
		http.Error(w, TE(r, "invalidId"), http.StatusBadRequest)
		return
	}

	// Verify caller is the agency manager
	uid := middleware.GetUserID(r)
	agency2, err := h.AgencyModel.GetByID(r.Context(), agencyID)
	if err != nil {
		http.Error(w, TE(r, "listingNotFound2"), http.StatusNotFound)
		return
	}
	if agency2.AgencyManagerID == nil || *agency2.AgencyManagerID != uid {
		http.Error(w, TE(r, "notAgencyPermission"), http.StatusForbidden)
		return
	}

	if userID == uid {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   TE(r, "managerCantRemoveSelf"),
		})
		return
	}

	result, err := h.UserModel.DB.ExecContext(r.Context(),
		`DELETE FROM group_members
		 WHERE group_id = (SELECT id FROM "groups" WHERE agency_id = $1 AND is_agency = true LIMIT 1)
		 AND user_id = $2`,
		agencyID, userID,
	)
	if err != nil {
		slog.Error("remove member error", "error", err)
		http.Error(w, TE(r, "genericError"), http.StatusInternalServerError)
		return
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		http.Error(w, TE(r, "listingNotFound2"), http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": TE(r, "listingDeleted"),
	})
}

// APIApproveMember approves or rejects a membership request.
// POST /api/agency/approve-member
func (h *AgencyHandler) APIApproveMember(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	var input struct {
		Action  string `json:"action"` // "approve" or "reject"
		GroupID int    `json:"group_id"`
		UserID  int    `json:"user_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, TE(r, "badRequest"), http.StatusBadRequest)
		return
	}
	if input.Action != "approve" && input.Action != "reject" {
		http.Error(w, "action must be 'approve' or 'reject'", http.StatusBadRequest)
		return
	}
	if input.GroupID < 1 || input.UserID < 1 {
		http.Error(w, "group_id and user_id are required", http.StatusBadRequest)
		return
	}

	// Verify caller is the manager of the agency that owns this group
	uid := middleware.GetUserID(r)
	var managerID sql.NullInt64
	err := h.UserModel.DB.QueryRowContext(r.Context(),
		`SELECT a.agency_manager_id FROM agencies a
		 JOIN "groups" g ON g.agency_id = a.id
		 WHERE g.id = $1 AND g.is_agency = true`, input.GroupID,
	).Scan(&managerID)
	if err != nil || !managerID.Valid || int(managerID.Int64) != uid {
		http.Error(w, "notAgencyPermission", http.StatusForbidden)
		return
	}

	var status string
	if input.Action == "approve" {
		status = "active"
	} else {
		status = "removed"
	}

	result, err := h.UserModel.DB.ExecContext(r.Context(),
		`UPDATE group_members SET status = $1
		 WHERE group_id = $2 AND user_id = $3 AND status = 'pending'`,
		status, input.GroupID, input.UserID,
	)
	if err != nil {
		slog.Error("approve member error", "error", err)
		http.Error(w, "Failed to update member status", http.StatusInternalServerError)
		return
	}
	rows, _ := result.RowsAffected()
	w.Header().Set("Content-Type", "application/json")
	if rows == 0 {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "No pending request found",
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": "Member " + input.Action + "d successfully",
	})
}

// APIAgencyListPosts returns paginated agency posts with responsable agent info.
// GET /api/agency/{id}/posts?offset=0&limit=50
func (h *AgencyHandler) APIAgencyListPosts(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	agencyIDStr := r.PathValue("id")
	agencyID, err := strconv.Atoi(agencyIDStr)
	if err != nil {
		http.Error(w, TE(r, "invalidId"), http.StatusBadRequest)
		return
	}

	offset := 0
	limit := 50
	if o := r.URL.Query().Get("offset"); o != "" {
		offset, _ = strconv.Atoi(o)
	}
	if l := r.URL.Query().Get("limit"); l != "" {
		limit, _ = strconv.Atoi(l)
		if limit > 100 {
			limit = 100
		}
	}
	sortCol := r.URL.Query().Get("sort_col")
	sortDir := r.URL.Query().Get("sort_dir")
	if sortDir != "asc" && sortDir != "desc" {
		sortDir = "desc"
	}
	// Whitelist for safe ORDER BY
	sortField := "l.created_at"
	switch sortCol {
	case "id":
		sortField = "l.id"
	case "title":
		sortField = "l.title"
	case "type":
		sortField = "l.offer_type"
	case "prop":
		sortField = "l.type"
	case "status":
		sortField = "l.status"
	case "owner":
		sortField = "u.first_name"
	case "aktiv":
		sortField = "l.active"
	case "date":
		sortField = "l.created_at"
	}
	orderClause := fmt.Sprintf("ORDER BY %s %s", sortField, sortDir)

	// Get agency group ID
	var groupID int
	err = h.UserModel.DB.QueryRowContext(r.Context(),
		`SELECT id FROM "groups" WHERE agency_id = $1 AND is_agency = true LIMIT 1`, agencyID,
	).Scan(&groupID)
	if err != nil {
		http.Error(w, TE(r, "listingNotFound2"), http.StatusNotFound)
		return
	}

	// Count total
	var total int
	err = h.UserModel.DB.QueryRowContext(r.Context(),
		`SELECT COUNT(*) FROM listings l
		 JOIN group_members gm ON gm.user_id = l.responsable_id AND gm.group_id = $1
		 WHERE (gm.status = 'active' OR gm.status IS NULL)`, groupID,
	).Scan(&total)
	if err != nil {
		total = 0
	}

	// Fetch posts
	query := fmt.Sprintf(
		`SELECT l.id, l.title, COALESCE(l.title_english, ''), COALESCE(l.title_italian, ''),
		        COALESCE(l.description, ''), l.offer_type, l.type, l.status, l.created_at, l.active,
		        COALESCE(u.first_name, ''), COALESCE(u.last_name, ''), COALESCE(u.username, ''),
		        COALESCE(l.price, 0), l.image
		 FROM listings l
		 JOIN group_members gm ON gm.user_id = l.responsable_id AND gm.group_id = $1
		 LEFT JOIN users u ON u.id = l.responsable_id
		 WHERE (gm.status = 'active' OR gm.status IS NULL)
		 %s
		 LIMIT $2 OFFSET $3`, orderClause,
	)
	rows, err := h.UserModel.DB.QueryContext(r.Context(), query, groupID, limit, offset)
	if err != nil {
		slog.Error("list agency posts error", "error", err)
		http.Error(w, TE(r, "internalError"), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type agencyPost struct {
		ID            int     `json:"id"`
		Title         string  `json:"title"`
		TitleEnglish  string  `json:"title_english"`
		TitleItalian  string  `json:"title_italian"`
		Description   string  `json:"description"`
		Price         float64 `json:"price"`
		OfferType     string  `json:"offer_type"`
		Type          string  `json:"type"`
		Status        string  `json:"status"`
		CreatedAt     string  `json:"created_at"`
		Active        bool    `json:"active"`
		RespFirstName string  `json:"resp_first_name"`
		RespLastName  string  `json:"resp_last_name"`
		RespUsername  string  `json:"resp_username"`
		Image         *string `json:"image"`
	}
	var posts []agencyPost
	for rows.Next() {
		var p agencyPost
		var createdAt sql.NullString
		if err := rows.Scan(&p.ID, &p.Title, &p.TitleEnglish, &p.TitleItalian,
			&p.Description, &p.OfferType, &p.Type, &p.Status, &createdAt, &p.Active,
			&p.RespFirstName, &p.RespLastName, &p.RespUsername, &p.Price, &p.Image); err != nil {
			slog.Error("scan agency post error", "error", err)
			continue
		}
		if createdAt.Valid {
			p.CreatedAt = createdAt.String[:10]
		}
		posts = append(posts, p)
	}
	if posts == nil {
		posts = []agencyPost{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"items": posts,
		"total": total,
	})
}

// APIChangeResponsable changes the responsable agent for a listing.
// POST /api/posts/change-responsable
func (h *AgencyHandler) APIChangeResponsable(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	var input struct {
		ListingID int `json:"listing_id"`
		NewUserID int `json:"new_user_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, TE(r, "badRequest"), http.StatusBadRequest)
		return
	}
	if input.ListingID < 1 || input.NewUserID < 1 {
		http.Error(w, "listing_id and new_user_id are required", http.StatusBadRequest)
		return
	}

	uid := middleware.GetUserID(r)

	// Verify user is agency manager OR the current owner of the listing
	var agencyID int
	err := h.UserModel.DB.QueryRowContext(r.Context(),
		`SELECT a.id FROM agencies a
		 JOIN "groups" g ON g.agency_id = a.id
		 JOIN group_members gm ON gm.group_id = g.id
		 JOIN listings l ON l.responsable_id = gm.user_id
		 WHERE (a.agency_manager_id = $1 OR l.responsable_id = $1) AND l.id = $2
		 AND g.is_agency = true
		 LIMIT 1`, uid, input.ListingID,
	).Scan(&agencyID)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "notAgencyPermission")})
		return
	}

	// Verify new user is a member of same agency
	var memberExists int
	err = h.UserModel.DB.QueryRowContext(r.Context(),
		`SELECT 1 FROM group_members gm
		 JOIN "groups" g ON g.id = gm.group_id
		 WHERE g.agency_id = $1 AND gm.user_id = $2
		 AND (gm.status = 'active' OR gm.status IS NULL)
		 LIMIT 1`, agencyID, input.NewUserID,
	).Scan(&memberExists)
	if err != nil {
		http.Error(w, "New responsable is not a member of this agency", http.StatusBadRequest)
		return
	}

	_, err = h.UserModel.DB.ExecContext(r.Context(),
		`UPDATE listings SET responsable_id = $1 WHERE id = $2`,
		input.NewUserID, input.ListingID,
	)
	if err != nil {
		slog.Error("change responsable error", "error", err)
		http.Error(w, "Failed to change responsable", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": TE(r, "profileUpdateSuccess"),
	})
}

// APIUpgradeUser upgrades a user to agent type.
// POST /api/user/upgrade
func (h *AgencyHandler) APIUpgradeUser(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	uid := middleware.GetUserID(r)

	// Check current user type
	var userType string
	err := h.UserModel.DB.QueryRowContext(r.Context(),
		`SELECT user_type FROM users WHERE id = $1`, uid,
	).Scan(&userType)
	if err != nil {
		http.Error(w, "User not found", http.StatusNotFound)
		return
	}

	if userType == "agent" {
		http.Error(w, "User is already an agent", http.StatusConflict)
		return
	}

	_, err = h.UserModel.DB.ExecContext(r.Context(),
		`UPDATE users SET type = 'agent' WHERE id = $1`, uid,
	)
	if err != nil {
		slog.Error("upgrade user error", "error", err)
		http.Error(w, "Failed to upgrade user", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": TE(r, "accountUpgraded"),
	})
}

// APIRequestMembership sends a membership request to an agency.
// POST /api/agency/request-membership
func (h *AgencyHandler) APIRequestMembership(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	var input struct {
		AgencyID int `json:"agency_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, TE(r, "badRequest"), http.StatusBadRequest)
		return
	}
	if input.AgencyID < 1 {
		http.Error(w, "agency_id is required", http.StatusBadRequest)
		return
	}

	uid := middleware.GetUserID(r)

	// Check user is an agent
	var userType string
	err := h.UserModel.DB.QueryRowContext(r.Context(), `SELECT user_type FROM users WHERE id = $1`, uid).Scan(&userType)
	if err != nil || userType != "agent" {
		http.Error(w, "Only agents can request agency membership", http.StatusForbidden)
		return
	}

	// Check not already in an agency
	var existing int
	err = h.UserModel.DB.QueryRowContext(r.Context(),
		`SELECT 1 FROM group_members gm
		 JOIN "groups" g ON g.id = gm.group_id
		 WHERE gm.user_id = $1 AND g.is_agency = true
		 AND (gm.status = 'active' OR gm.status IS NULL)
		 LIMIT 1`, uid,
	).Scan(&existing)
	if err == nil {
		http.Error(w, "You are already a member of an agency", http.StatusConflict)
		return
	}

	// Check no pending request
	err = h.UserModel.DB.QueryRowContext(r.Context(),
		`SELECT 1 FROM group_members gm
		 JOIN "groups" g ON g.id = gm.group_id
		 WHERE gm.user_id = $1 AND g.is_agency = true AND gm.status = 'pending'
		 LIMIT 1`, uid,
	).Scan(&existing)
	if err == nil {
		http.Error(w, "You already have a pending request", http.StatusConflict)
		return
	}

	// Find agency group
	var groupID int
	var groupName string
	err = h.UserModel.DB.QueryRowContext(r.Context(),
		`SELECT id, name FROM "groups" WHERE agency_id = $1 AND is_agency = true LIMIT 1`,
		input.AgencyID,
	).Scan(&groupID, &groupName)
	if err != nil {
		http.Error(w, TE(r, "listingNotFound2"), http.StatusNotFound)
		return
	}

	// Insert request
	var userName string
	h.UserModel.DB.QueryRowContext(r.Context(), `SELECT first_name || ' ' || last_name FROM users WHERE id = $1`, uid).Scan(&userName)

	_, err = h.UserModel.DB.ExecContext(r.Context(),
		`INSERT INTO group_members (group_id, user_id, group_name, user_name, status)
		 VALUES ($1, $2, $3, $4, 'pending')
		 ON CONFLICT (group_id, user_id) DO UPDATE SET status = 'pending', user_name = $4, group_name = $3`,
		groupID, uid, groupName, userName,
	)
	if err != nil {
		slog.Error("request membership error", "error", err)
		http.Error(w, "Failed to send request", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": TE(r, "messageSent"),
	})
}

// APICancelRequest cancels a pending membership request.
// POST /api/agency/cancel-request
func (h *AgencyHandler) APICancelRequest(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, TE(r, "unauthorized"), http.StatusUnauthorized)
		return
	}

	uid := middleware.GetUserID(r)

	result, err := h.UserModel.DB.ExecContext(r.Context(),
		`DELETE FROM group_members
		 WHERE user_id = $1
		 AND group_id IN (SELECT id FROM "groups" WHERE is_agency = true)
		 AND status = 'pending'`,
		uid,
	)
	if err != nil {
		slog.Error("cancel request error", "error", err)
		http.Error(w, "Failed to cancel request", http.StatusInternalServerError)
		return
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		http.Error(w, "No pending request found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": TE(r, "listingDeleted"),
	})
}

// renderTemplate is a helper to render an HTML template.
func (h *AgencyHandler) renderTemplate(w http.ResponseWriter, r *http.Request, tmpl string, data map[string]interface{}) {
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

	// Add translations for client-side use
	if _, ok := data["I18N"]; !ok {
		if lang, ok := data["Lang"].(string); ok {
			translations := i18n.GetAllForLanguage(lang)
			if jsonBytes, err := json.Marshal(translations); err == nil {
				data["I18N"] = template.JS(string(jsonBytes))
			}
		}
	}

	tmplPath := h.TemplateDir + "/" + tmpl
	// Include the seo_head partial if it exists
	files := []string{tmplPath}
	partialPath := "internal/templates/partials/seo_head.html"
	if _, err := os.Stat(partialPath); err == nil {
		files = append(files, partialPath)
	}
	t, err := template.New(filepath.Base(tmplPath)).Funcs(sharedFuncs()).ParseFiles(files...)
	if err != nil {
		slog.Error("template parse error", "template", tmpl, "error", err)
		http.Error(w, TE(r, "internalError"), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.Execute(w, data); err != nil {
		slog.Error("template execute error", "template", tmpl, "error", err)
	}
}

// Helper to build query values from a string
func getQueryValue(query []string) string {
	if len(query) > 0 {
		return strings.TrimSpace(query[0])
	}
	return ""
}
