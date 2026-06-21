package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"database/sql"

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

	flags, _ := h.getDashboardFlags(r.Context(), user)

	if err := r.ParseMultipartForm(32 << 20); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "badRequest")})
		return
	}

	title := strings.TrimSpace(r.FormValue("title"))
	content := strings.TrimSpace(r.FormValue("description"))
	if title == "" || content == "" {
		h.renderTemplate(w, r, "new_post.html", map[string]interface{}{
			"User":                user,
			"PageTitle":           "Krijo postim",
			"Error":               TE(r, "titleAndDescriptionRequired"),
			"Features":            h.loadFeaturesForType(r.Context(), "apartment"),
			"UserType":            flags["UserType"],
			"ShowCreateAgency":    flags["ShowCreateAgency"],
			"ShowNewPost":         flags["ShowNewPost"],
			"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
			"IsManager":           flags["IsManager"],
			"ShowRequestAgency":   flags["ShowRequestAgency"],
			"AgencyName":          flags["AgencyName"],
			"AgencyID":            flags["AgencyID"],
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
			slog.Error("CreatePost: ParseMultipartForm error", "error", err)
		}
	}

	var files []*multipart.FileHeader
	if r.MultipartForm != nil {
		files = r.MultipartForm.File["media[]"]
	}
	// Enforce max 10 images
	if len(files) > 10 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "max10Images")})
		return
	}
	slog.Info("CreatePost: files received", "count", len(files), "multipart_nil", r.MultipartForm == nil)
	var paths []string
	if len(files) > 0 {
		shard := imageShardPath()
		os.MkdirAll(h.MediaDir+"/medium_img/"+shard, 0755)
		os.MkdirAll(h.MediaDir+"/thumb/"+shard, 0755)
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
			// Save to temp file first
			tmpPath := "/tmp/" + filename
			tmpDst, _ := os.Create(tmpPath)
			if tmpDst == nil {
				src.Close()
				continue
			}
			io.Copy(tmpDst, src)
			tmpDst.Close()
			src.Close()
			// Resize to medium (1000px) for detail page
			medPath := h.MediaDir + "/medium_img/" + shard + filename
			if err := resizeAndSave(tmpPath, medPath, 1000); err != nil {
				slog.Warn("medium resize error, using original", "error", err)
				copyFile(tmpPath, medPath)
			}
			// Resize to thumb (500px) for listing cards
			thumbPath := h.MediaDir + "/thumb/" + shard + filename
			if err := resizeAndSave(tmpPath, thumbPath, 500); err != nil {
				slog.Warn("thumb resize error, using original", "error", err)
				copyFile(tmpPath, thumbPath)
			}
			os.Remove(tmpPath)
			// Store the shard path so template can prepend /media/img/{size}/
			paths = append(paths, shard+filename)
		}
		if len(paths) > 0 {
			b, _ := json.Marshal(paths)
			s := string(b)
			imagesJSON = &s
		}
	}

	var primaryImage *string
	if len(paths) > 0 {
		// Use user-selected primary image if available and valid
		formPrimary := ""
		if r.MultipartForm != nil {
			formPrimary = r.FormValue("primary_image")
		}
		found := false
		if formPrimary != "" {
			for _, p := range paths {
				if p == formPrimary {
					primaryImage = &p
					found = true
					break
				}
			}
		}
		if !found {
			p := paths[0]
			primaryImage = &p
		}
	}

	listedBy := "owner"
	if user.UserType == "agent" {
		listedBy = "agent"
	}
	uid := user.ID

	// Check balance and deduct credits BEFORE creating listing
	agencyID := h.getUserAgencyID(uid)
	ok, deductErr := h.CreditService.UseCredits(&uid, agencyID, pendingCredits, "use_create_post", nil)
	if deductErr != nil {
		slog.Error("dashboard: credit check error", "error", deductErr)
		h.renderTemplate(w, r, "new_post.html", map[string]interface{}{
			"User":                user,
			"PageTitle":           "Krijo postim",
			"Error":               TE(r, "creditCheckError") + " " + deductErr.Error(),
			"Features":            h.loadFeaturesForType(r.Context(), "apartment"),
			"UserType":            flags["UserType"],
			"ShowCreateAgency":    flags["ShowCreateAgency"],
			"ShowNewPost":         flags["ShowNewPost"],
			"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
			"IsManager":           flags["IsManager"],
			"ShowRequestAgency":   flags["ShowRequestAgency"],
			"AgencyName":          flags["AgencyName"],
			"AgencyID":            flags["AgencyID"],
		})
		return
	}
	if !ok {
		h.renderTemplate(w, r, "new_post.html", map[string]interface{}{
			"User":                user,
			"PageTitle":           "Krijo postim",
			"Error":               TE(r, "buyCreditsPrompt"),
			"Features":            h.loadFeaturesForType(r.Context(), "apartment"),
			"UserType":            flags["UserType"],
			"ShowCreateAgency":    flags["ShowCreateAgency"],
			"ShowNewPost":         flags["ShowNewPost"],
			"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
			"IsManager":           flags["IsManager"],
			"ShowRequestAgency":   flags["ShowRequestAgency"],
			"AgencyName":          flags["AgencyName"],
			"AgencyID":            flags["AgencyID"],
		})
		return
	}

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
		AuditImages:        true,
		ListedBy:           &listedBy,
		ResponsableID:      &uid,
		Status:             "pending",
		Active:             true,
		ShowMobile:         showMobile,
	}

	id, err := h.ListingModel.Create(r.Context(), listing)
	if err != nil {
		slog.Error("dashboard: create listing error", "error", err)
		h.renderTemplate(w, r, "new_post.html", map[string]interface{}{
			"User":                user,
			"PageTitle":           "Krijo postim",
			"Error":               TE(r, "postCreationError"),
			"Features":            h.loadFeaturesForType(r.Context(), "apartment"),
			"UserType":            flags["UserType"],
			"ShowCreateAgency":    flags["ShowCreateAgency"],
			"ShowNewPost":         flags["ShowNewPost"],
			"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
			"IsManager":           flags["IsManager"],
			"ShowRequestAgency":   flags["ShowRequestAgency"],
			"AgencyName":          flags["AgencyName"],
			"AgencyID":            flags["AgencyID"],
		})
		return
	}

	slog.Info("Listing created: ", "id", id, "title", title, "user_id", uid)

	// Record images in media_manager for audit
	for _, p := range paths {
		mediaURL := "media/img/original_img/" + p
		h.ListingModel.DB.ExecContext(r.Context(),
			`INSERT INTO media_manager (media_url, listing_id, user_id, avatar, to_audit, audit_status)
			 VALUES ($1, $2, $3, false, true, NULL)`,
			mediaURL, id, uid,
		)
	}

	http.Redirect(w, r, "/posts?created=1", http.StatusSeeOther)
}

// UpdatePost handles listing update (POST /api/posts/update).
func (h *DashboardHandler) UpdatePost(w http.ResponseWriter, r *http.Request) {
	if !h.requireAuth(w, r) {
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		return
	}

	if err := r.ParseMultipartForm(32 << 20); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "badRequest")})
		return
	}

	idStr := r.FormValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "invalidId")})
		return
	}

	// Verify ownership
	listing, err := h.ListingModel.GetByID(r.Context(), id)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "listingNotFound")})
		return
	}
	if listing.ResponsableID == nil || (*listing.ResponsableID != user.ID && !h.isUserAgencyManagerForListing(r.Context(), user.ID, id)) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "forbidden")})
		return
	}

	title := strings.TrimSpace(r.FormValue("title"))
	content := strings.TrimSpace(r.FormValue("description"))
	if title == "" || content == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "titleAndDescriptionRequired")})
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

	var yearBuilt *int
	if y, err := strconv.Atoi(r.FormValue("year_built")); err == nil && y >= 1800 && y <= 2100 {
		yearBuilt = &y
	}

	var kati *int
	if k, err := strconv.Atoi(r.FormValue("kati")); err == nil && k >= 0 {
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

	// Handle media upload: merge existing kept images + new uploads
	var imagesJSON *string
	if r.MultipartForm == nil {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			slog.Error("UpdatePost: ParseMultipartForm error", "error", err)
		}
	}

	// Start with existing images (from listing loaded earlier)
	var keptImages []string
	if listing.Images != nil && *listing.Images != "" {
		json.Unmarshal([]byte(*listing.Images), &keptImages)
	}

	// Remove images the user marked for removal
	removedRaw := r.FormValue("removed_images")
	if removedRaw != "" {
		var toRemove []string
		if err := json.Unmarshal([]byte(removedRaw), &toRemove); err == nil && len(toRemove) > 0 {
			removeSet := make(map[string]bool, len(toRemove))
			for _, f := range toRemove {
				removeSet[f] = true
			}
			var filtered []string
			for _, img := range keptImages {
				if !removeSet[img] {
					filtered = append(filtered, img)
				}
			}
			keptImages = filtered
		}
	}

	// Track new image paths for media_manager insert
	var newImagePaths []string

	// Add new uploaded files
	var files []*multipart.FileHeader
	if r.MultipartForm != nil {
		files = r.MultipartForm.File["media[]"]
	}
	// Enforce max 10 images total
	if len(keptImages)+len(files) > 10 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "max10Images")})
		return
	}
	if len(files) > 0 {
		shard := imageShardPath()
		os.MkdirAll(h.MediaDir+"/medium_img/"+shard, 0755)
		os.MkdirAll(h.MediaDir+"/thumb/"+shard, 0755)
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
			// Save to temp file first
			tmpPath := "/tmp/" + filename
			tmpDst, _ := os.Create(tmpPath)
			if tmpDst == nil {
				src.Close()
				continue
			}
			io.Copy(tmpDst, src)
			tmpDst.Close()
			src.Close()
			// Resize to medium (1000px) for detail page
			medPath := h.MediaDir + "/medium_img/" + shard + filename
			if err := resizeAndSave(tmpPath, medPath, 1000); err != nil {
				slog.Warn("medium resize error, using original", "error", err)
				copyFile(tmpPath, medPath)
			}
			// Resize to thumb (500px) for listing cards
			thumbPath := h.MediaDir + "/thumb/" + shard + filename
			if err := resizeAndSave(tmpPath, thumbPath, 500); err != nil {
				slog.Warn("thumb resize error, using original", "error", err)
				copyFile(tmpPath, thumbPath)
			}
			os.Remove(tmpPath)
			keptImages = append(keptImages, shard+filename)
			newImagePaths = append(newImagePaths, shard+filename)
		}
	}

	// Serialize final image list
	if len(keptImages) > 0 {
		b, _ := json.Marshal(keptImages)
		s := string(b)
		imagesJSON = &s
	}

	var primaryImage *string
	if len(keptImages) > 0 {
		// Use user-selected primary image if available and valid
		formPrimary := ""
		if r.MultipartForm != nil {
			formPrimary = r.FormValue("primary_image")
		}
		found := false
		if formPrimary != "" {
			for _, p := range keptImages {
				if p == formPrimary {
					primaryImage = &p
					found = true
					break
				}
			}
		}
		if !found {
			p := keptImages[0]
			primaryImage = &p
		}
	}

	listing.Title = title
	listing.TitleEnglish = titleEng
	listing.TitleItalian = titleIta
	listing.Type = propType
	listing.OfferType = offerType
	listing.Price = price
	listing.Currency = currency
	listing.Rooms = bedrooms
	listing.Bathrooms = bathrooms
	listing.Area = area
	listing.YearBuilt = yearBuilt
	listing.Kati = kati
	listing.Address = address
	listing.City = city
	listing.County = county
	listing.Lat = lat
	listing.Lng = lng
	listing.Image = primaryImage
	listing.Images = imagesJSON
	listing.Description = &content
	listing.DescriptionEnglish = descEng
	listing.DescriptionItalian = descIta
	listing.FeatureIDs = featureIDsJSON
	listing.IsFeatured = isFeatured
	listing.ShowMobile = showMobile

	// Set status back to pending for review (like old PHP app)
	listing.Status = "pending"
	listing.PendingCredits = listing.PendingCredits + 1

	// Charge 1 credit
	uid := user.ID
	agencyID := h.getUserAgencyID(uid)
	if ok, err := h.CreditService.UseCredits(&uid, agencyID, 1, "use_edit_post", &listing.ID); err != nil {
		slog.Error("dashboard: update listing credit error", "error", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusPaymentRequired)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "insufficientCreditsDb")})
		return
	} else if !ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusPaymentRequired)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "insufficientCredits")})
		return
	}

	if err := h.ListingModel.Update(r.Context(), listing); err != nil {
		slog.Error("dashboard: update listing error", "error", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "failedToUpdateListing")})
		return
	}

	// Record new images in media_manager for audit
	for _, p := range newImagePaths {
		mediaURL := "media/img/original_img/" + p
		h.ListingModel.DB.ExecContext(r.Context(),
			`INSERT INTO media_manager (media_url, listing_id, user_id, avatar, to_audit, audit_status)
			 VALUES ($1, $2, $3, false, true, NULL)`,
			mediaURL, listing.ID, uid,
		)
	}

	http.Redirect(w, r, "/posts?updated=1", http.StatusSeeOther)
}

// CreatePostSimple handles listing creation for simple users (POST /api/posts/create-simple).
// Same logic as CreatePost but returns JSON on all paths (no redirects, no renderTemplate).
func (h *DashboardHandler) CreatePostSimple(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if !h.requireAuth(w, r) {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "pleaseLogin")})
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "userNotFound")})
		return
	}

	if err := r.ParseMultipartForm(32 << 20); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "badRequest")})
		return
	}

	title := strings.TrimSpace(r.FormValue("title"))
	content := strings.TrimSpace(r.FormValue("description"))
	if title == "" || content == "" {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "titleAndDescriptionRequired")})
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
	if r.MultipartForm == nil {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			slog.Error("CreatePostSimple: ParseMultipartForm error", "error", err)
		}
	}

	var files []*multipart.FileHeader
	if r.MultipartForm != nil {
		files = r.MultipartForm.File["media[]"]
	}
	// Enforce max 10 images
	if len(files) > 10 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "max10Images")})
		return
	}
	var paths []string
	if len(files) > 0 {
		shard := imageShardPath()
		os.MkdirAll(h.MediaDir+"/medium_img/"+shard, 0755)
		os.MkdirAll(h.MediaDir+"/thumb/"+shard, 0755)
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
			tmpPath := "/tmp/" + filename
			tmpDst, _ := os.Create(tmpPath)
			if tmpDst == nil {
				src.Close()
				continue
			}
			io.Copy(tmpDst, src)
			tmpDst.Close()
			src.Close()
			medPath := h.MediaDir + "/medium_img/" + shard + filename
			if err := resizeAndSave(tmpPath, medPath, 1000); err != nil {
				slog.Warn("medium resize error, using original", "error", err)
				copyFile(tmpPath, medPath)
			}
			thumbPath := h.MediaDir + "/thumb/" + shard + filename
			if err := resizeAndSave(tmpPath, thumbPath, 500); err != nil {
				slog.Warn("thumb resize error, using original", "error", err)
				copyFile(tmpPath, thumbPath)
			}
			os.Remove(tmpPath)
			paths = append(paths, shard+filename)
		}
		if len(paths) > 0 {
			b, _ := json.Marshal(paths)
			s := string(b)
			imagesJSON = &s
		}
	}

	var primaryImage *string
	if len(paths) > 0 {
		// Use user-selected primary image if available and valid
		formPrimary := ""
		if r.MultipartForm != nil {
			formPrimary = r.FormValue("primary_image")
		}
		found := false
		if formPrimary != "" {
			for _, p := range paths {
				if p == formPrimary {
					primaryImage = &p
					found = true
					break
				}
			}
		}
		if !found {
			p := paths[0]
			primaryImage = &p
		}
	}

	listedBy := "owner"
	if user.UserType == "agent" {
		listedBy = "agent"
	}
	uid := user.ID

	// Check balance and deduct credits BEFORE creating listing (simple users, no agency)
	if ok, deductErr := h.CreditService.UseCredits(&uid, nil, pendingCredits, "use_create_post", nil); deductErr != nil {
		slog.Error("dashboard: create simple credit error", "error", deductErr)
		w.WriteHeader(http.StatusPaymentRequired)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "creditCheckError")})
		return
	} else if !ok {
		w.WriteHeader(http.StatusPaymentRequired)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "buyCreditsPrompt")})
		return
	}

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
		AuditImages:        true,
		ListedBy:           &listedBy,
		ResponsableID:      &uid,
		Status:             "pending",
		Active:             true,
		ShowMobile:         showMobile,
	}

	id, err := h.ListingModel.Create(r.Context(), listing)
	if err != nil {
		slog.Error("dashboard: create listing simple error", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "postCreationError")})
		return
	}

	// Record images in media_manager for audit (matching PHP dashboard_create_post_media.php pattern)
	for _, p := range paths {
		mediaURL := "media/img/original_img/" + p
		h.ListingModel.DB.ExecContext(r.Context(),
			`INSERT INTO media_manager (media_url, listing_id, user_id, avatar, to_audit, audit_status)
			 VALUES ($1, $2, $3, false, true, NULL)`,
			mediaURL, id, uid,
		)
	}

	slog.Info("Listing created via simple: ", "id", id, "title", title, "user_id", uid)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": TE(r, "postCreated"),
		"id":      id,
	})
}

// UpdatePostSimple handles listing update for simple users (POST /api/posts/update-simple).
// Same logic as UpdatePost but returns JSON on all paths.
func (h *DashboardHandler) UpdatePostSimple(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if !h.requireAuth(w, r) {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "pleaseLogin")})
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "userNotFound")})
		return
	}

	if err := r.ParseMultipartForm(32 << 20); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "badRequest")})
		return
	}

	idStr := r.FormValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "invalidId")})
		return
	}

	listing, err := h.ListingModel.GetByID(r.Context(), id)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "listingNotFound")})
		return
	}
	if listing.ResponsableID == nil || *listing.ResponsableID != user.ID {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "notPostOwner")})
		return
	}

	title := strings.TrimSpace(r.FormValue("title"))
	content := strings.TrimSpace(r.FormValue("description"))
	if title == "" || content == "" {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "titleAndDescriptionRequired")})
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

	var yearBuilt *int
	if y, err := strconv.Atoi(r.FormValue("year_built")); err == nil && y >= 1800 && y <= 2100 {
		yearBuilt = &y
	}

	var kati *int
	if k, err := strconv.Atoi(r.FormValue("kati")); err == nil && k >= 0 {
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

	// Handle media upload: merge existing kept images + new uploads
	var imagesJSON *string
	if r.MultipartForm == nil {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			slog.Error("UpdatePostSimple: ParseMultipartForm error", "error", err)
		}
	}

	var keptImages []string
	if listing.Images != nil && *listing.Images != "" {
		json.Unmarshal([]byte(*listing.Images), &keptImages)
	}

	removedRaw := r.FormValue("removed_images")
	var toRemove []string
	if removedRaw != "" {
		if err := json.Unmarshal([]byte(removedRaw), &toRemove); err == nil && len(toRemove) > 0 {
			removeSet := make(map[string]bool, len(toRemove))
			for _, f := range toRemove {
				removeSet[f] = true
			}
			var filtered []string
			for _, img := range keptImages {
				if !removeSet[img] {
					filtered = append(filtered, img)
				}
			}
			keptImages = filtered
		}
	}

	// Mark removed images in media_manager as to_be_deleted
	if len(toRemove) > 0 {
		for _, removed := range toRemove {
			mediaURL := "media/img/original_img/" + removed
			h.ListingModel.DB.ExecContext(r.Context(),
				`UPDATE media_manager SET status = 'archived' WHERE listing_id = $1 AND media_url = $2`,
				listing.ID, mediaURL,
			)
		}
	}

	var files []*multipart.FileHeader
	if r.MultipartForm != nil {
		files = r.MultipartForm.File["media[]"]
	}
	// Enforce max 10 images total
	if len(keptImages)+len(files) > 10 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "max10Images")})
		return
	}
	var newImagePaths []string
	if len(files) > 0 {
		shard := imageShardPath()
		os.MkdirAll(h.MediaDir+"/medium_img/"+shard, 0755)
		os.MkdirAll(h.MediaDir+"/thumb/"+shard, 0755)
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
			tmpPath := "/tmp/" + filename
			tmpDst, _ := os.Create(tmpPath)
			if tmpDst == nil {
				src.Close()
				continue
			}
			io.Copy(tmpDst, src)
			tmpDst.Close()
			src.Close()
			medPath := h.MediaDir + "/medium_img/" + shard + filename
			if err := resizeAndSave(tmpPath, medPath, 1000); err != nil {
				slog.Warn("medium resize error, using original", "error", err)
				copyFile(tmpPath, medPath)
			}
			thumbPath := h.MediaDir + "/thumb/" + shard + filename
			if err := resizeAndSave(tmpPath, thumbPath, 500); err != nil {
				slog.Warn("thumb resize error, using original", "error", err)
				copyFile(tmpPath, thumbPath)
			}
			os.Remove(tmpPath)
			newPath := shard + filename
			keptImages = append(keptImages, newPath)
			newImagePaths = append(newImagePaths, newPath)
		}
	}

	if len(keptImages) > 0 {
		b, _ := json.Marshal(keptImages)
		s := string(b)
		imagesJSON = &s
	}

	var primaryImage *string
	if len(keptImages) > 0 {
		// Use user-selected primary image if available and valid
		formPrimary := ""
		if r.MultipartForm != nil {
			formPrimary = r.FormValue("primary_image")
		}
		found := false
		if formPrimary != "" {
			for _, p := range keptImages {
				if p == formPrimary {
					primaryImage = &p
					found = true
					break
				}
			}
		}
		if !found {
			p := keptImages[0]
			primaryImage = &p
		}
	}

	listing.Title = title
	listing.TitleEnglish = titleEng
	listing.TitleItalian = titleIta
	listing.Type = propType
	listing.OfferType = offerType
	listing.Price = price
	listing.Currency = currency
	listing.Rooms = bedrooms
	listing.Bathrooms = bathrooms
	listing.Area = area
	listing.YearBuilt = yearBuilt
	listing.Kati = kati
	listing.Address = address
	listing.City = city
	listing.County = county
	listing.Lat = lat
	listing.Lng = lng
	listing.Image = primaryImage
	listing.Images = imagesJSON
	listing.Description = &content
	listing.DescriptionEnglish = descEng
	listing.DescriptionItalian = descIta
	listing.FeatureIDs = featureIDsJSON
	listing.IsFeatured = isFeatured
	listing.ShowMobile = showMobile
	listing.Status = "pending"
	listing.PendingCredits = listing.PendingCredits + 1

	uid := user.ID
	agencyID := h.getUserAgencyID(uid)
	if ok, err := h.CreditService.UseCredits(&uid, agencyID, 1, "use_edit_post", &listing.ID); err != nil {
		slog.Error("dashboard: update listing simple credit error", "error", err)
		w.WriteHeader(http.StatusPaymentRequired)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "insufficientCreditsDb")})
		return
	} else if !ok {
		w.WriteHeader(http.StatusPaymentRequired)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "insufficientCredits")})
		return
	}

	if err := h.ListingModel.Update(r.Context(), listing); err != nil {
		slog.Error("dashboard: update listing simple error", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"error": TE(r, "failedToUpdateListing")})
		return
	}

	// Record new images in media_manager for audit
	for _, p := range newImagePaths {
		mediaURL := "media/img/original_img/" + p
		h.ListingModel.DB.ExecContext(r.Context(),
			`INSERT INTO media_manager (media_url, listing_id, user_id, avatar, to_audit, audit_status)
			 VALUES ($1, $2, $3, false, true, NULL)`,
			mediaURL, listing.ID, uid,
		)
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": TE(r, "postUpdated"),
		"id":      listing.ID,
	})
}

// GetFeaturesForType returns features for a given property type (JSON).
// GET /api/features?type=apartment
func (h *DashboardHandler) GetFeaturesForType(w http.ResponseWriter, r *http.Request) {
	propType := r.URL.Query().Get("type")
	allowed := map[string]bool{
		"apartment": true, "house": true, "villa": true,
		"office": true, "warehouse": true,
		"land_plot": true, "land_agricultural": true,
	}
	if !allowed[propType] {
		propType = "apartment"
	}
	features, err := h.ListingModel.GetFeaturesForPropertyType(r.Context(), propType)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": "failed to load features"})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(features)
}

// loadFeaturesForType fetches features for a given property type.
func (h *DashboardHandler) loadFeaturesForType(ctx context.Context, propertyType string) []models.Feature {
	if propertyType == "" {
		propertyType = "apartment"
	}
	features, err := h.ListingModel.GetFeaturesForPropertyType(ctx, propertyType)
	if err != nil {
		slog.Error("dashboard: load features for type error", "property_type", propertyType, "error", err)
		return []models.Feature{}
	}
	return features
}

// RevivePost reactivates an expired listing (POST /api/posts/revive).
func (h *DashboardHandler) RevivePost(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if !h.requireAuth(w, r) {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "unauthorized")})
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "userNotFound")})
		return
	}
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "badRequest")})
		return
	}
	idStr := r.FormValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "invalidId")})
		return
	}
	listing, err := h.ListingModel.GetByID(r.Context(), id)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "listingNotFound")})
		return
	}
	if listing.ResponsableID == nil || (*listing.ResponsableID != user.ID && !h.isUserAgencyManagerForListing(r.Context(), user.ID, id)) {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "forbidden")})
		return
	}

	// Deduct 1 credit before reviving (use agency credits if applicable)
	uid := user.ID
	agencyID := h.getUserAgencyID(uid)
	if ok, creditErr := h.CreditService.UseCredits(&uid, agencyID, 1, "use_revive_post", &id); creditErr != nil {
		slog.Error("dashboard: revive credit error", "error", creditErr)
		w.WriteHeader(http.StatusPaymentRequired)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "creditCheckError")})
		return
	} else if !ok {
		w.WriteHeader(http.StatusPaymentRequired)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "insufficientCreditsRefresh")})
		return
	}

	validUntil := time.Now().AddDate(0, 0, 30).Format("2006-01-02")
	_, dbErr := h.ListingModel.DB.Exec(`UPDATE listings SET status = 'pending', active = true, valid_until = $1 WHERE id = $2`, validUntil, id)
	if dbErr != nil {
		slog.Error("dashboard: revive post db error", "error", dbErr)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "postRevived")})
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "message": "Post revived"})
}

// ToggleActive toggles the active flag of a listing (POST /api/posts/toggle-active).
func (h *DashboardHandler) ToggleActive(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if !h.requireAuth(w, r) {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "unauthorized")})
		return
	}
	user := h.getUser(w, r)
	if user == nil {
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "userNotFound")})
		return
	}
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "badRequest")})
		return
	}
	idStr := r.FormValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "invalidId")})
		return
	}
	activeStr := r.FormValue("active")
	active := activeStr == "1"
	listing, err := h.ListingModel.GetByID(r.Context(), id)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "listingNotFound")})
		return
	}
	if listing.ResponsableID == nil || (*listing.ResponsableID != user.ID && !h.isUserAgencyManagerForListing(r.Context(), user.ID, id)) {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "error": TE(r, "forbidden")})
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

// isUserAgencyManagerForListing checks if the user is the agency manager for the listing's agency.
func (h *DashboardHandler) isUserAgencyManagerForListing(ctx context.Context, uid, listingID int) bool {
	var exists int
	err := h.UserModel.DB.QueryRowContext(ctx,
		`SELECT 1 FROM agencies a
		 JOIN "groups" g ON g.agency_id = a.id
		 JOIN group_members gm ON gm.group_id = g.id AND gm.status = 'active'
		 JOIN listings l ON l.responsable_id = gm.user_id
		 WHERE a.agency_manager_id = $1 AND l.id = $2
		 LIMIT 1`, uid, listingID,
	).Scan(&exists)
	return err == nil
}

// getUserAgencyID returns the agency ID for a user if they belong to an agency.
// Returns nil if the user is not an agent, not in an agency, or not found.
func (h *DashboardHandler) getUserAgencyID(uid int) *int {
	if h.UserModel == nil || h.UserModel.DB == nil {
		return nil
	}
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
		uid,
	).Scan(&foundAgencyID)
	if err != nil || !foundAgencyID.Valid {
		return nil
	}
	aid := int(foundAgencyID.Int64)
	return &aid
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
		http.Error(w, TE(r, "invalidId"), http.StatusBadRequest)
		return
	}

	listing, err := h.ListingModel.GetByID(r.Context(), id)
	if err != nil {
		http.Error(w, TE(r, "listingNotFound"), http.StatusNotFound)
		return
	}

	isManager := h.isUserAgencyManagerForListing(r.Context(), user.ID, id)
	isOwner := listing.ResponsableID != nil && *listing.ResponsableID == user.ID

	if !isOwner && !isManager {
		http.Error(w, TE(r, "forbidden"), http.StatusForbidden)
		return
	}

	// Fetch owner name
	var ownerName string
	if listing.ResponsableID != nil {
		h.UserModel.DB.QueryRow(
			`SELECT COALESCE(first_name, '') || ' ' || COALESCE(last_name, '') FROM users WHERE id = $1`,
			*listing.ResponsableID,
		).Scan(&ownerName)
	}
	if ownerName == "" {
		ownerName = "I panjohur"
	}

	// Fetch agency members for change-owner dropdown (manager or owner in agency)
	type memberItem struct {
		ID        int    `json:"id"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
	}
	var agencyMembers []memberItem
	if isManager || isOwner {
		// Find the agency this user belongs to
		rows, err := h.UserModel.DB.Query(
			`SELECT u.id, COALESCE(u.first_name, ''), COALESCE(u.last_name, '')
			 FROM group_members gm
			 JOIN "groups" g ON g.id = gm.group_id AND g.is_agency = true
			 JOIN users u ON u.id = gm.user_id
			 JOIN group_members gm2 ON gm2.group_id = g.id AND gm2.user_id = $1 AND gm2.status = 'active'
			 WHERE gm.status = 'active'
			 ORDER BY u.first_name, u.last_name`, user.ID,
		)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var m memberItem
				if err := rows.Scan(&m.ID, &m.FirstName, &m.LastName); err == nil {
					agencyMembers = append(agencyMembers, m)
				}
			}
		}
	}
	if agencyMembers == nil {
		agencyMembers = []memberItem{}
	}

	canChangeOwner := isManager || isOwner

	features := h.loadFeaturesForType(r.Context(), listing.Type)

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

	// Fetch media_manager records with audit status for this listing
	type mediaStatus struct {
		MediaURL    string
		AuditStatus *string
		Reason      *string
	}
	var mediaStatuses []mediaStatus
	mediaRows, err := h.UserModel.DB.QueryContext(r.Context(),
		`SELECT media_url, audit_status, COALESCE(reason_failed, '') FROM media_manager WHERE listing_id = $1 AND avatar = false ORDER BY id`,
		id)
	if err == nil {
		defer mediaRows.Close()
		for mediaRows.Next() {
			var ms mediaStatus
			var reason string
			if err := mediaRows.Scan(&ms.MediaURL, &ms.AuditStatus, &reason); err == nil {
				if reason != "" {
					ms.Reason = &reason
				}
				mediaStatuses = append(mediaStatuses, ms)
			}
		}
	}
	if mediaStatuses == nil {
		mediaStatuses = []mediaStatus{}
	}

	flags, _ := h.getDashboardFlags(r.Context(), user)

	h.renderTemplate(w, r, "new_post.html", map[string]interface{}{
		"User":             user,
		"PageTitle":        "Redakto postim",
		"Listing":          listing,
		"Features":         features,
		"IsEdit":           true,
		"PrimaryImage":     derefStr(listing.Image),
		"SelectedFeatures": featureMap,
		"EditImages":       editImages,
		"EditLat": func() string {
			if listing.Lat != nil {
				return fmt.Sprintf("%.7f", *listing.Lat)
			}
			return ""
		}(),
		"EditLng": func() string {
			if listing.Lng != nil {
				return fmt.Sprintf("%.7f", *listing.Lng)
			}
			return ""
		}(),
		"UserType":            flags["UserType"],
		"ShowCreateAgency":    flags["ShowCreateAgency"],
		"ShowMyAgencyProfile": flags["ShowMyAgencyProfile"],
		"IsManager":           flags["IsManager"],
		"ShowRequestAgency":   flags["ShowRequestAgency"],
		"AgencyName":          flags["AgencyName"],
		"AgencyID":            flags["AgencyID"],
		"OwnerName":           ownerName,
		"AgencyMembersJSON":   template.JS(func() string { b, _ := json.Marshal(agencyMembers); return string(b) }()),
		"CanChangeOwner":      canChangeOwner,
		"MediaStatusesJSON":   template.JS(func() string { b, _ := json.Marshal(mediaStatuses); return string(b) }()),
	})
}