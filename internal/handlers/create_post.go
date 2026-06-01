package handlers

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/danyholgerson-jpg/pronal-go/internal/models"
)

// CreatePost handles new listing creation (POST /api/posts/create).
func (h *DashboardHandler) CreatePost(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}

	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	title := strings.TrimSpace(r.FormValue("title"))
	content := strings.TrimSpace(r.FormValue("description"))
	if title == "" || content == "" {
		h.renderTemplate(w, r, "new_post.html", map[string]interface{}{
			"User":      user,
			"PageTitle": "Krijo postim",
			"Error":     "Titulli dhe përshkrimi janë të detyrueshëm.",
			"Features":  h.loadFeatures(),
		})
		return
	}

	offerType := r.FormValue("offer_type")
	if offerType != "rent" && offerType != "sale" {
		offerType = "sale"
	}

	propType := r.FormValue("type")
	allowedTypes := map[string]bool{"apartment": true, "house": true, "villa": true, "office": true, "warehouse": true, "land_plot": true, "land_agricultural": true}
	if !allowedTypes[propType] {
		propType = "apartment"
	}

	priceStr := r.FormValue("price")
	price := 0.0
	if priceStr != "" {
		if p, err := strconv.ParseFloat(priceStr, 64); err == nil && p >= 0 {
			price = p
		}
	}

	currency := r.FormValue("currency")
	if currency == "" {
		currency = "EUR"
	}

	bedrooms, _ := strconv.Atoi(r.FormValue("bedrooms"))
	bathrooms, _ := strconv.Atoi(r.FormValue("bathrooms"))
	area, _ := strconv.Atoi(r.FormValue("area"))

	yearBuiltStr := r.FormValue("year_built")
	var yearBuilt *int
	if y, err := strconv.Atoi(yearBuiltStr); err == nil && y >= 1800 && y <= 2100 {
		yearBuilt = &y
	}

	katiStr := r.FormValue("kati")
	var kati *int
	if k, err := strconv.Atoi(katiStr); err == nil && k >= 0 {
		kati = &k
	}

	address := r.FormValue("address")
	city := r.FormValue("city")
	county := r.FormValue("county")

	var lat, lng *float64
	if latStr := r.FormValue("lat"); latStr != "" {
		if l, err := strconv.ParseFloat(latStr, 64); err == nil && l >= -90 && l <= 90 {
			lat = &l
		}
	}
	if lngStr := r.FormValue("lng"); lngStr != "" {
		if l, err := strconv.ParseFloat(lngStr, 64); err == nil && l >= -180 && l <= 180 {
			lng = &l
		}
	}

	// Multi-language fields
	var titleEng, titleIta *string
	if te := strings.TrimSpace(r.FormValue("title_english")); te != "" {
		titleEng = &te
	}
	if ti := strings.TrimSpace(r.FormValue("title_italian")); ti != "" {
		titleIta = &ti
	}

	var descEng, descIta *string
	if de := strings.TrimSpace(r.FormValue("description_english")); de != "" {
		descEng = &de
	}
	if di := strings.TrimSpace(r.FormValue("description_italian")); di != "" {
		descIta = &di
	}

	// Features
	featureIDs := r.Form["feature_ids[]"]
	var featureIDsJSON *string
	if len(featureIDs) > 0 {
		ids := make([]int, 0, len(featureIDs))
		for _, fid := range featureIDs {
			if id, err := strconv.Atoi(fid); err == nil && id > 0 {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			b, _ := json.Marshal(ids)
			s := string(b)
			featureIDsJSON = &s
		}
	}

	isFeatured := r.FormValue("is_featured") == "1"
	showMobile := r.FormValue("show_mobile") != "0"
	pendingCredits := 1
	if isFeatured {
		pendingCredits = 6
	}

	// Handle media upload
	var imagesJSON *string
	
	// Ensure multipart form is parsed
	if r.MultipartForm == nil {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			log.Printf("CreatePost: ParseMultipartForm error: %v", err)
		}
	}
	
	var files []*multipart.FileHeader
	if r.MultipartForm != nil {
		files = r.MultipartForm.File["media[]"]
	}
	log.Printf("CreatePost: files received: %d, MultipartForm nil: %v", len(files), r.MultipartForm == nil)
	var paths []string
	if len(files) > 0 {
		uploadDir := "/var/www/html/pronal/media/img/medium_img/"
		os.MkdirAll(uploadDir, 0755)
		for _, fh := range files {
			src, err := fh.Open()
			if err != nil {
				continue
			}
			ext := filepath.Ext(fh.Filename)
			if ext == "" {
				ext = ".jpg"
			}
			filename := fmt.Sprintf("listing_%d_%d%s", user.ID, time.Now().UnixNano(), ext)
			dstPath := uploadDir + filename
			dst, err := os.Create(dstPath)
			if err != nil {
				src.Close()
				continue
			}
			io.Copy(dst, src)
			dst.Close()
			src.Close()
			// Store just the filename (template prepends /media/img/medium_img/)
			paths = append(paths, filename)
		}
		if len(paths) > 0 {
			b, _ := json.Marshal(paths)
			s := string(b)
			imagesJSON = &s
		}
	}

	var primaryImage *string
	if len(paths) > 0 {
		p := paths[0]
		primaryImage = &p
	}

	listedBy := "owner"
	uid := user.ID

	listing := &models.Listing{
		Title:              title,
		TitleEnglish:       titleEng,
		TitleItalian:       titleIta,
		Type:               propType,
		OfferType:          offerType,
		Price:              price,
		Currency:           currency,
		Rooms:              bedrooms,
		Bathrooms:          bathrooms,
		Area:               area,
		YearBuilt:          yearBuilt,
		Kati:               kati,
		Address:            address,
		City:               city,
		County:             county,
		Lat:                lat,
		Lng:                lng,
		Image:              primaryImage,
		Images:             imagesJSON,
		Description:        &content,
		DescriptionEnglish: descEng,
		DescriptionItalian: descIta,
		FeatureIDs:         featureIDsJSON,
		IsFeatured:         isFeatured,
		IsNew:              true,
		PendingCredits:     pendingCredits,
		ListedBy:           &listedBy,
		ResponsableID:      &uid,
		Status:             "pending",
		Active:             true,
		ShowMobile:         showMobile,
	}

	id, err := h.ListingModel.Create(listing)
	if err != nil {
		log.Printf("dashboard: create listing error: %v", err)
		h.renderTemplate(w, r, "new_post.html", map[string]interface{}{
			"User":      user,
			"PageTitle": "Krijo postim",
			"Error":     "Gabim gjatë krijimit të postimit.",
			"Features":  h.loadFeatures(),
		})
		return
	}

	log.Printf("Listing created: id=%d, title=%s, user_id=%d", id, title, uid)
	http.Redirect(w, r, "/posts?created=1", http.StatusSeeOther)
}

// loadFeatures is a helper to fetch features for re-rendering the form.
func (h *DashboardHandler) loadFeatures() []models.Feature {
	features, err := h.ListingModel.GetFeatures()
	if err != nil {
		log.Printf("dashboard: load features error: %v", err)
		return []models.Feature{}
	}
	return features
}

// RevivePost reactivates an expired listing (POST /api/posts/revive).
func (h *DashboardHandler) RevivePost(w http.ResponseWriter, r *http.Request) {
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
	idStr := r.FormValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Invalid ID"})
		return
	}
	listing, err := h.ListingModel.GetByID(id)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Listing not found"})
		return
	}
	if listing.ResponsableID == nil || *listing.ResponsableID != user.ID {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Forbidden"})
		return
	}
	_, dbErr := h.ListingModel.DB.Exec(`UPDATE listings SET status = 'pending', active = true WHERE id = $1`, id)
	if dbErr != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Failed to revive post"})
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "message": "Post revived"})
}

// ToggleActive toggles the active flag of a listing (POST /api/posts/toggle-active).
func (h *DashboardHandler) ToggleActive(w http.ResponseWriter, r *http.Request) {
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
	idStr := r.FormValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Invalid ID"})
		return
	}
	activeStr := r.FormValue("active")
	active := activeStr == "1"
	listing, err := h.ListingModel.GetByID(id)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Listing not found"})
		return
	}
	if listing.ResponsableID == nil || *listing.ResponsableID != user.ID {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Forbidden"})
		return
	}
	_, dbErr := h.ListingModel.DB.Exec(`UPDATE listings SET active = $1 WHERE id = $2`, active, id)
	if dbErr != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": "Failed to update"})
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "message": "Updated"})
}

// EditPostPage renders the edit post page.
func (h *DashboardHandler) EditPostPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}

	idStr := r.PathValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		http.Error(w, "Invalid ID", http.StatusBadRequest)
		return
	}

	listing, err := h.ListingModel.GetByID(id)
	if err != nil {
		http.Error(w, "Listing not found", http.StatusNotFound)
		return
	}
	if listing.ResponsableID == nil || *listing.ResponsableID != user.ID {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	features := h.loadFeatures()

	// Parse selected feature IDs for edit mode
	var selectedFeatures []int
	if listing.FeatureIDs != nil && *listing.FeatureIDs != "" {
		json.Unmarshal([]byte(*listing.FeatureIDs), &selectedFeatures)
	}
	featureMap := make(map[int]bool)
	for _, fid := range selectedFeatures {
		featureMap[fid] = true
	}

	// Parse images for edit mode
	var editImages []string
	if listing.Images != nil && *listing.Images != "" {
		json.Unmarshal([]byte(*listing.Images), &editImages)
	}
	if editImages == nil {
		editImages = []string{}
	}

	h.renderTemplate(w, r, "new_post.html", map[string]interface{}{
		"User":             user,
		"PageTitle":        "Redakto postim",
		"Listing":          listing,
		"Features":         features,
		"IsEdit":           true,
		"SelectedFeatures": featureMap,
		"EditImages":       editImages,
	})
}
