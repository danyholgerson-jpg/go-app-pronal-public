package handlers

import (
	"encoding/json"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
)

// AgencyHandler holds dependencies for agency-related handlers.
type AgencyHandler struct {
	AgencyModel  *models.AgencyModel
	UserModel    *models.UserModel
	ListingModel *models.ListingModel
	TemplateDir  string
}

// AgencyProfile renders the public agency profile page.
// GET /agency/{id}
func (h *AgencyHandler) AgencyProfile(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "Invalid agency ID", http.StatusBadRequest)
		return
	}

	agency, err := h.AgencyModel.GetByID(id)
	if err != nil {
		if err == models.ErrNotFound {
			lang := middleware.GetLang(r)
			h.renderTemplate(w, r, "agency_profile.html", map[string]interface{}{
				"Lang":            lang,
				"IsAuthenticated": middleware.IsAuthenticated(r),
				"UserID":          middleware.GetUserIDStr(r),
				"Error":           "Agency not found",
			})
			return
		}
		log.Printf("get agency error: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Get agency members (agents)
	members, err := h.getAgencyMembers(agency.ID)
	if err != nil {
		log.Printf("get agency members error: %v", err)
		members = []agencyMember{}
	}

	// Get agency listings
	listings, _, err := h.ListingModel.Search(map[string][]string{
		"agency_id": {strconv.Itoa(agency.ID)},
	}, 0, 50)
	if err != nil {
		log.Printf("get agency listings error: %v", err)
		listings = []models.Listing{}
	}

	lang := middleware.GetLang(r)
	data := map[string]interface{}{
		"Lang":            lang,
		"IsAuthenticated": middleware.IsAuthenticated(r),
		"UserID":          middleware.GetUserIDStr(r),
		"Agency":          agency,
		"Members":         members,
		"Listings":        listings,
	}

	h.renderTemplate(w, r, "agency_profile.html", data)
}

// AgentProfile renders the public agent profile page.
// GET /agent/{id}
func (h *AgencyHandler) AgentProfile(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "Invalid agent ID", http.StatusBadRequest)
		return
	}

	user, err := h.UserModel.FindByID(id)
	if err != nil {
		if err == models.ErrNotFound {
			lang := middleware.GetLang(r)
			h.renderTemplate(w, r, "agent_profile.html", map[string]interface{}{
				"Lang":            lang,
				"IsAuthenticated": middleware.IsAuthenticated(r),
				"UserID":          middleware.GetUserIDStr(r),
				"Error":           "Agent not found",
			})
			return
		}
		log.Printf("get agent error: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Get agent's listings
	listings, total, err := h.ListingModel.Search(map[string][]string{
		"responsable_id": {strconv.Itoa(user.ID)},
	}, 0, 50)
	if err != nil {
		log.Printf("get agent listings error: %v", err)
		listings = []models.Listing{}
		total = 0
	}

	lang := middleware.GetLang(r)
	data := map[string]interface{}{
		"Lang":            lang,
		"IsAuthenticated": middleware.IsAuthenticated(r),
		"UserID":          middleware.GetUserIDStr(r),
		"Agent":           user,
		"Listings":        listings,
		"TotalListings":   total,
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
func (h *AgencyHandler) getAgencyMembers(agencyID int) ([]agencyMember, error) {
	rows, err := h.UserModel.DB.Query(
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
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	var input struct {
		Name        string  `json:"name"`
		Slug        string  `json:"slug"`
		Email       string  `json:"email"`
		Phone       string  `json:"phone"`
		Description *string `json:"description,omitempty"`
		Website     *string `json:"website,omitempty"`
		Address     *string `json:"address,omitempty"`
		City        *string `json:"city,omitempty"`
		County      *string `json:"county,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "Invalid JSON body", http.StatusBadRequest)
		return
	}

	if input.Name == "" || input.Slug == "" || input.Email == "" {
		http.Error(w, "name, slug, and email are required", http.StatusBadRequest)
		return
	}

	agency := &models.Agency{
		Name:        input.Name,
		Slug:        input.Slug,
		Email:       input.Email,
		Phone:       input.Phone,
		Description: input.Description,
		Website:     input.Website,
		Address:     input.Address,
		City:        input.City,
		County:      input.County,
		IsVerified:  false,
		Active:      true,
		Subscription: "free",
		Credits:     0,
		DefaultLang: "sq",
	}

	id, err := h.AgencyModel.Create(agency)
	if err != nil {
		log.Printf("create agency error: %v", err)
		http.Error(w, "Failed to create agency", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"id":      id,
		"message": "Agency created successfully",
	})
}

// APIUpdateAgency handles PUT /api/agency/{id} (JSON body).
func (h *AgencyHandler) APIUpdateAgency(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAuthenticated(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	idStr := r.PathValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "Invalid agency ID", http.StatusBadRequest)
		return
	}

	agency, err := h.AgencyModel.GetByID(id)
	if err != nil {
		if err == models.ErrNotFound {
			http.Error(w, "Agency not found", http.StatusNotFound)
			return
		}
		log.Printf("get agency error: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	var input struct {
		Name        *string `json:"name,omitempty"`
		Slug        *string `json:"slug,omitempty"`
		Email       *string `json:"email,omitempty"`
		Phone       *string `json:"phone,omitempty"`
		Description *string `json:"description,omitempty"`
		Website     *string `json:"website,omitempty"`
		Address     *string `json:"address,omitempty"`
		City        *string `json:"city,omitempty"`
		County      *string `json:"county,omitempty"`
		Active      *bool   `json:"active,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "Invalid JSON body", http.StatusBadRequest)
		return
	}

	if input.Name != nil {
		agency.Name = *input.Name
	}
	if input.Slug != nil {
		agency.Slug = *input.Slug
	}
	if input.Email != nil {
		agency.Email = *input.Email
	}
	if input.Phone != nil {
		agency.Phone = *input.Phone
	}
	if input.Description != nil {
		agency.Description = input.Description
	}
	if input.Website != nil {
		agency.Website = input.Website
	}
	if input.Address != nil {
		agency.Address = input.Address
	}
	if input.City != nil {
		agency.City = input.City
	}
	if input.County != nil {
		agency.County = input.County
	}
	if input.Active != nil {
		agency.Active = *input.Active
	}

	if err := h.AgencyModel.Update(agency); err != nil {
		log.Printf("update agency error: %v", err)
		http.Error(w, "Failed to update agency", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Agency updated successfully",
	})
}

// APIListAgencies handles GET /api/agencies.
func (h *AgencyHandler) APIListAgencies(w http.ResponseWriter, r *http.Request) {
	agencies, err := h.AgencyModel.List()
	if err != nil {
		log.Printf("list agencies error: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(agencies)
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

	tmplPath := h.TemplateDir + "/" + tmpl
	t, err := template.ParseFiles(tmplPath)
	if err != nil {
		log.Printf("template parse error (%s): %v", tmpl, err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.Execute(w, data); err != nil {
		log.Printf("template execute error (%s): %v", tmpl, err)
	}
}

// Helper to build query values from a string
func getQueryValue(query []string) string {
	if len(query) > 0 {
		return strings.TrimSpace(query[0])
	}
	return ""
}
