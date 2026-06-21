package handlers

import (
	"encoding/json"
	"html/template"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/danyholgerson-jpg/pronal-go/internal/i18n"
	"github.com/danyholgerson-jpg/pronal-go/internal/middleware"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
	"github.com/danyholgerson-jpg/pronal-go/internal/seo"
)

// sharedFuncs returns template.FuncMap shared across all handlers.
func sharedFuncs() template.FuncMap {
	return template.FuncMap{
		"t": func(category, key string, lang string) string {
			return i18n.Get(category, key, lang)
		},
		"slug":      seo.Slug,
		"stripHTML": seo.StripHTML,
	}
}

// ListingsHandler holds dependencies for listing-related handlers.
type ListingsHandler struct {
	ListingModel  *models.ListingModel
	UserModel     *models.UserModel
	TemplateDir   string
	ListingsCache *middleware.Cache
	DetailCache   *middleware.Cache
}

// I18nHelper provides access to the i18n translations.
type I18nHelper struct {
	TranslationsPath string
}

// HomePage renders the homepage with the new split-panel design.
func (h *ListingsHandler) HomePage(w http.ResponseWriter, r *http.Request) {
	lang := middleware.GetLang(r)
	sessionID := middleware.SessionIDFromRequest(r)
	csrfToken := middleware.GetCSRFToken(sessionID)
	middleware.SetCSRFCookie(w, sessionID)

	// Generate hreflang URLs for the canonical page
	canonical := "https://pronaal.com/"
	hreflangSQ := canonical
	hreflangEN := "https://pronaal.com/en"
	hreflangIT := "https://pronaal.com/it"

	// Fetch server-side listings for SEO (first page, no filters)
	serverListings, totalListings, err := h.ListingModel.SearchCards(r.Context(), map[string][]string{}, 0, 24)
	if err != nil {
		slog.Error("homepage: search cards error", "error", err)
		serverListings = []models.ListingCard{}
		totalListings = 0
	}

	// Serialize listings as JSON for JS
	serverListingsJSON := "[]"
	if len(serverListings) > 0 {
		jsonBytes, jsonErr := json.Marshal(serverListings)
		if jsonErr == nil {
			// Escape for JS string injection
			raw := string(jsonBytes)
			// Escape single quotes for JS string
			serverListingsJSON = strings.ReplaceAll(raw, "'", "\\'")
		}
	}

	seoTitle := "Prona & Apartamente në Shitje dhe me Qira në Shqipëri | PronaAL"
	seoDesc := "Gjej apartamente, vila dhe troje për shitje e me qira në Tiranë, Durrës dhe gjithë Shqipërinë. Platforma më e lehtë për të gjetur pronën e ëndrrave."

	if lang == "en" {
		seoTitle = "Properties for Sale & Rent in Albania | PronaAL"
		seoDesc = "Find apartments, villas and land for sale and rent in Tirana, Durres and all Albania. The easiest platform to find your dream property."
		hreflangSQ = "https://pronaal.com/sq"
		hreflangEN = "https://pronaal.com/"
		hreflangIT = "https://pronaal.com/it"
		canonical = "https://pronaal.com/en"
	} else if lang == "it" {
		seoTitle = "Proprietà in Vendita e Affitto in Albania | PronaAL"
		seoDesc = "Trova appartamenti, ville e terreni in vendita e affitto a Tirana, Durazzo e in tutta l'Albania. La piattaforma più semplice per trovare la tua proprietà dei sogni."
		hreflangSQ = "https://pronaal.com/sq"
		hreflangEN = "https://pronaal.com/"
		canonical = "https://pronaal.com/it"
	}

	data := map[string]interface{}{
		"Lang":            lang,
		"IsAuthenticated": middleware.IsAuthenticated(r),
		"UserID":          middleware.GetUserIDStr(r),
		"CSRFToken":       csrfToken,
		"SEO": seo.BuildSEO(
			seoTitle,
			seoDesc,
			canonical,
			"https://pronaal.com/static/og-default.jpg",
			"website",
			false,
		),
		"HrefLangSQ": hreflangSQ,
		"HrefLangEN": hreflangEN,
		"HrefLangIT": hreflangIT,
		"ServerListings":  serverListings,
		"TotalListings":   totalListings,
		"ServerListingsJSON": serverListingsJSON,
	}

	h.renderTemplate(w, r, "home.html", data)
}

// PropertyDetail renders the property detail page.
func (h *ListingsHandler) PropertyDetail(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	// Support both /property/{id} and /property/{id}-{slug} by splitting on first dash
	idPart := idStr
	if idx := strings.Index(idStr, "-"); idx > 0 {
		idPart = idStr[:idx]
	}

	id, err := strconv.Atoi(idPart)
	if err != nil {
		http.Error(w, TE(r, "invalidId"), http.StatusBadRequest)
		return
	}

	// Check detail cache (60s TTL for listing object)
	var listing *models.Listing
	cacheKey := "detail:" + idStr
	if h.DetailCache != nil {
		if cached := h.DetailCache.GetObject(cacheKey); cached != nil {
			if l, ok := cached.(*models.Listing); ok {
				listing = l
			}
		}
	}

	if listing == nil {
		listing, err = h.ListingModel.GetByID(r.Context(), id)
		if err != nil {
			if err == models.ErrNotFound {
				lang := middleware.GetLang(r)
				w.WriteHeader(http.StatusNotFound)
				data := map[string]interface{}{
					"Lang":            lang,
					"IsAuthenticated": middleware.IsAuthenticated(r),
					"UserID":          middleware.GetUserIDStr(r),
					"Error":           "Post not found",
					"SEO": seo.BuildSEO(
						"Page Not Found | PronaAL",
						"The requested property listing could not be found.",
						"https://pronaal.com/property/"+idStr,
						"", "website", true,
					),
					"HrefLangSQ": "https://pronaal.com/",
					"HrefLangEN": "https://pronaal.com/en",
					"HrefLangIT": "https://pronaal.com/it",
				}
				h.renderTemplate(w, r, "property_detail.html", data)
				return
			}
			slog.Error("get listing error", "error", err)
			http.Error(w, TE(r, "internalError"), http.StatusInternalServerError)
			return
		}
		// Cache the listing for subsequent requests
		if h.DetailCache != nil {
			h.DetailCache.SetObject(cacheKey, listing)
		}
	}

	// Slug check: if URL has slug part, verify it matches; otherwise redirect to canonical
	expectedSlug := seo.GenerateSlugFromParts(listing.Title, listing.City, listing.Type)
	if idx := strings.Index(idStr, "-"); idx > 0 {
		// Has slug - verify it matches
		urlSlug := idStr[idx+1:]
		if urlSlug != expectedSlug {
			// Mismatched slug - redirect to canonical
			canonicalPath := "/property/" + strconv.Itoa(listing.ID) + "-" + expectedSlug
			http.Redirect(w, r, canonicalPath, http.StatusMovedPermanently)
			return
		}
	} else {
		// No slug in URL - redirect to canonical with slug
		canonicalPath := "/property/" + strconv.Itoa(listing.ID) + "-" + expectedSlug
		http.Redirect(w, r, canonicalPath, http.StatusMovedPermanently)
		return
	}

	uid := middleware.GetUserID(r)
	isOwner := listing.ResponsableID != nil && *listing.ResponsableID == uid
	if !listing.Active || (listing.Status != "active" && !isOwner) {
		lang := middleware.GetLang(r)
		w.WriteHeader(http.StatusNotFound)
		data := map[string]interface{}{
			"Lang":            lang,
			"IsAuthenticated": middleware.IsAuthenticated(r),
			"UserID":          middleware.GetUserIDStr(r),
			"Error":           "Ky postim nuk eshte me aktiv.",
			"SEO": seo.BuildSEO(
				"Page Not Found | PronaAL",
				"This property listing is no longer active.",
				"https://pronaal.com/property/"+idStr,
				"", "website", true,
			),
			"HrefLangSQ": "https://pronaal.com/",
			"HrefLangEN": "https://pronaal.com/en",
			"HrefLangIT": "https://pronaal.com/it",
		}
		h.renderTemplate(w, r, "property_detail.html", data)
		return
	}

	lang := middleware.GetLang(r)

	// Fetch owner info (the responsable)
	var ownerInfo map[string]interface{}
	if listing.ResponsableID != nil {
		owner, err := h.UserModel.FindByID(r.Context(), *listing.ResponsableID)
		if err == nil && owner != nil {
			email := owner.Email
			phone := ""
			if owner.MobilePhone != "" {
				phone = owner.MobilePhone
			}
			ownerInfo = map[string]interface{}{
				"Name":        owner.FirstName + " " + owner.LastName,
				"Email":       email,
				"Phone":       phone,
				"Avatar":      owner.AvatarLink,
				"HasWhatsApp": owner.HasWhatsApp,
			}
		}
	}
	if ownerInfo == nil {
		ownerInfo = map[string]interface{}{
			"Name":        "Pronar",
			"Email":       "",
			"Phone":       "",
			"HasWhatsApp": false,
		}
	}

	// Parse images JSON into a slice for template iteration
	var imageList []string
	if listing.Images != nil && *listing.Images != "" {
		if err := json.Unmarshal([]byte(*listing.Images), &imageList); err != nil {
			imageList = []string{}
		}
	}
	// Filter out rejected (banned) images from public view
	if len(imageList) > 0 {
		var rejectedPaths []string
		mRows, mErr := h.ListingModel.DB.QueryContext(r.Context(),
			`SELECT media_url FROM media_manager WHERE listing_id = $1 AND audit_status = 'rejected'`,
			id)
		if mErr == nil {
			for mRows.Next() {
				var mu string
				mRows.Scan(&mu)
				if mu != "" {
					rejPath := strings.Replace(mu, "media/img/original_img/", "", 1)
					rejectedPaths = append(rejectedPaths, rejPath)
				}
			}
			mRows.Close()
		}
		if len(rejectedPaths) > 0 {
			var filtered []string
			for _, img := range imageList {
				isRejected := false
				for _, rp := range rejectedPaths {
					if img == rp {
						isRejected = true
						break
					}
				}
				if !isRejected {
					filtered = append(filtered, img)
				}
			}
			imageList = filtered
			// If primary image is rejected, auto-fallback to first approved image
			if listing.Image != nil && *listing.Image != "" {
				isRejectedPrimary := false
				for _, rp := range rejectedPaths {
					if *listing.Image == rp {
						isRejectedPrimary = true
						break
					}
				}
				if isRejectedPrimary && len(imageList) > 0 {
					listing.Image = &imageList[0]
				}
			}
		}
	}
	if imageList == nil {
		imageList = []string{}
	}

	// Parse feature IDs and fetch feature names
	var features []models.Feature
	if listing.FeatureIDs != nil && *listing.FeatureIDs != "" {
		var idList []int
		if err := json.Unmarshal([]byte(*listing.FeatureIDs), &idList); err == nil && len(idList) > 0 {
			feats, fErr := h.ListingModel.GetFeaturesByIDsAndType(r.Context(), idList, listing.Type)
			if fErr == nil {
				features = feats
				// Resolve feature names to user's language
				lang := middleware.GetLang(r)
				for i := range features {
					features[i].Name = features[i].NameForLang(lang)
				}
			}
		}
	}
	if features == nil {
		features = []models.Feature{}
	}

	lat := 0.0
	lng := 0.0
	if listing.Lat != nil {
		lat = *listing.Lat
	}
	if listing.Lng != nil {
		lng = *listing.Lng
	}

	listedByStr := ""
	if listing.ListedBy != nil {
		listedByStr = *listing.ListedBy
	}

// Build SEO for this listing
	seoCanonical := "https://pronaal.com/property/" + strconv.Itoa(listing.ID) + "-" + expectedSlug
	hreflangSQ := seoCanonical
	hreflangEN := seoCanonical
	hreflangIT := seoCanonical

	// Use localized title/description based on lang
	var seoTitle, seoDesc string
	var offerLabel string
	if listing.OfferType == "rent" {
		offerLabel = "Me Qira"
	} else {
		offerLabel = "Ne Shitje"
	}

	switch lang {
	case "en":
		if listing.TitleEnglish != nil && *listing.TitleEnglish != "" {
			seoTitle = *listing.TitleEnglish + " - " + listing.City + " | " + offerLabel + " | PronaAL"
		} else {
			seoTitle = listing.Title + " - " + listing.City + " | " + offerLabel + " | PronaAL"
		}
		offerLabel = "For " + strings.ToLower(offerLabel)
		if listing.DescriptionEnglish != nil && *listing.DescriptionEnglish != "" {
			seoDesc = seo.StripHTML(*listing.DescriptionEnglish)
		}
	case "it":
		if listing.TitleItalian != nil && *listing.TitleItalian != "" {
			seoTitle = *listing.TitleItalian + " - " + listing.City + " | " + offerLabel + " | PronaAL"
		} else {
			seoTitle = listing.Title + " - " + listing.City + " | " + offerLabel + " | PronaAL"
		}
		if listing.DescriptionItalian != nil && *listing.DescriptionItalian != "" {
			seoDesc = seo.StripHTML(*listing.DescriptionItalian)
		}
	default:
		seoTitle = listing.Title + " - " + listing.City + " | " + offerLabel + " | PronaAL"
		if listing.Description != nil && *listing.Description != "" {
			seoDesc = seo.StripHTML(*listing.Description)
		}
	}

	// Fallback description
	if seoDesc == "" {
		seoDesc = listing.Type + " " + strconv.Itoa(listing.Rooms) + " dhoma, " + strconv.Itoa(listing.Area) + " m2 ne " + listing.City + ". Cmimi: " + strconv.FormatFloat(listing.Price, 'f', 0, 64) + " EUR."
	}

	// OG image - first image from listing
	ogImage := "https://pronaal.com/static/og-default.jpg"
	if len(imageList) > 0 {
		ogImage = "https://pronaal.com/media/img/medium_img/" + imageList[0]
	}

	// Compute localized title/description for the current language
	localizedTitle := listing.Title
	localizedDesc := ""
	if listing.Description != nil {
		localizedDesc = *listing.Description
	}
	switch lang {
	case "en":
		if listing.TitleEnglish != nil && *listing.TitleEnglish != "" {
			localizedTitle = *listing.TitleEnglish
		}
		if listing.DescriptionEnglish != nil && *listing.DescriptionEnglish != "" {
			localizedDesc = *listing.DescriptionEnglish
		}
	case "it":
		if listing.TitleItalian != nil && *listing.TitleItalian != "" {
			localizedTitle = *listing.TitleItalian
		}
		if listing.DescriptionItalian != nil && *listing.DescriptionItalian != "" {
			localizedDesc = *listing.DescriptionItalian
		}
	}

	// Also expose all localized variants for client-side switching
	listingTitles := map[string]string{
		"sq": listing.Title,
		"en": listing.Title,
		"it": listing.Title,
	}
	listingDescs := map[string]string{
		"sq": localizedDesc,
		"en": localizedDesc,
		"it": localizedDesc,
	}
	if listing.TitleEnglish != nil && *listing.TitleEnglish != "" {
		listingTitles["en"] = *listing.TitleEnglish
	}
	if listing.TitleItalian != nil && *listing.TitleItalian != "" {
		listingTitles["it"] = *listing.TitleItalian
	}
	if listing.DescriptionEnglish != nil && *listing.DescriptionEnglish != "" {
		listingDescs["en"] = *listing.DescriptionEnglish
	}
	if listing.DescriptionItalian != nil && *listing.DescriptionItalian != "" {
		listingDescs["it"] = *listing.DescriptionItalian
	}
	listingTitlesJSON, _ := json.Marshal(listingTitles)
	listingDescsJSON, _ := json.Marshal(listingDescs)

	sessionID := middleware.SessionIDFromRequest(r)
	csrfToken := middleware.GetCSRFToken(sessionID)
	middleware.SetCSRFCookie(w, sessionID)

	data := map[string]interface{}{
		"Lang":            lang,
		"IsAuthenticated": middleware.IsAuthenticated(r),
		"UserID":          middleware.GetUserIDStr(r),
		"CSRFToken":       csrfToken,
		"Listing":         listing,
		"LocalizedTitle":  localizedTitle,
		"LocalizedDesc":   localizedDesc,
		"ListingTitlesJSON": template.JS(listingTitlesJSON),
		"ListingDescsJSON":  template.JS(listingDescsJSON),
		"Owner":           ownerInfo,
		"Images":          imageList,
		"Features":        features,
		"Lat":             lat,
		"Lng":             lng,
		"ListedByStr":     listedByStr,
		"SEO": seo.BuildSEO(seoTitle, seoDesc, seoCanonical, ogImage, "product", false),
		"HrefLangSQ": hreflangSQ,
		"HrefLangEN": hreflangEN,
		"HrefLangIT": hreflangIT,
	}

	h.renderTemplate(w, r, "property_detail.html", data)
}

// APIListings handles the API endpoint for listing data.
// Query parameters:
//   - All filter keys (search_type, offer_type, min_price, max_price, etc.)
//   - for_map=1 — returns JSON array of map pins
//   - count_only=1 — returns JSON object with count
//   - id=N — returns JSON object of a single listing
//   - offset=N, limit=N — pagination
func (h *ListingsHandler) APIListings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	query := r.URL.Query()

	// Build filters map from query parameters (all keys)
	filters := make(map[string][]string)
	for key, vals := range query {
		// Skip pagination and special keys
		if key == "offset" || key == "limit" || key == "for_map" || key == "count_only" || key == "id" {
			continue
		}
		filters[key] = vals
	}

	// Cache check for listing queries (not for single listing by ID)
	cacheKey := r.URL.RawQuery
	isSingleID := query.Get("id") != ""

	if !isSingleID && h.ListingsCache != nil {
		if cached := h.ListingsCache.Get(cacheKey); cached != nil {
			w.Write(cached)
			return
		}
	}

	// Handle the "propertyType" special case: PHP's getQueryValues collects
	// ALL values for the same key. Our map already handles multiple values.

	// Check for single listing by ID
	if idStr := query.Get("id"); idStr != "" {
		id, err := strconv.Atoi(idStr)
		if err != nil {
			json.NewEncoder(w).Encode(map[string]string{"error": TE(r, "invalidId")})
			return
		}
		listing, err := h.ListingModel.GetByID(r.Context(), id)
		if err != nil {
			if err == models.ErrNotFound {
				w.WriteHeader(http.StatusNotFound)
				json.NewEncoder(w).Encode(map[string]string{"error": TE(r, "listingNotFound2")})
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"error": TE(r, "internalError")})
			return
		}
		json.NewEncoder(w).Encode(listing)
		return
	}

	// Handle map pins request
	if query.Get("for_map") == "1" {
		pins, err := h.ListingModel.GetMapPins(r.Context(), filters)
		if err != nil {
			slog.Error("get map pins error", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"error": TE(r, "internalError")})
			return
		}
		json.NewEncoder(w).Encode(pins)
		return
	}

	// Handle count-only request with lightweight query
	if query.Get("count_only") == "1" {
		total, err := h.ListingModel.Count(r.Context(), filters)
		if err != nil {
			slog.Error("count listings error", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"error": TE(r, "internalError")})
			return
		}
		json.NewEncoder(w).Encode(map[string]int{"count": total})
		return
	}

	// Standard search with pagination — use lightweight card query for grid views
	offset := 0
	limit := 12
	if o, err := strconv.Atoi(query.Get("offset")); err == nil && o >= 0 {
		offset = o
	}
	if l, err := strconv.Atoi(query.Get("limit")); err == nil && l > 0 && l <= 100 {
		limit = l
	}

	listings, total, err := h.ListingModel.SearchCards(r.Context(), filters, offset, limit)
	if err != nil {
		slog.Error("search listings error", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": TE(r, "internalError")})
		return
	}

	response := map[string]interface{}{
		"listings": listings,
		"total":    total,
		"limit":    limit,
		"offset":   offset,
	}

	// Cache the response
	if h.ListingsCache != nil {
		data, err := json.Marshal(response)
		if err == nil {
			h.ListingsCache.Set(cacheKey, data)
		}
	}

	json.NewEncoder(w).Encode(response)
}

// renderTemplate is a helper to render an HTML template.
func (h *ListingsHandler) renderTemplate(w http.ResponseWriter, r *http.Request, tmpl string, data map[string]interface{}) {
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

	tmplPath := h.TemplateDir + "/" + tmpl
	partialPath := "internal/templates/partials/seo_head.html"

	// Parse both the page template and the partial
	files := []string{tmplPath, partialPath}
	if _, err := os.Stat(partialPath); os.IsNotExist(err) {
		files = []string{tmplPath}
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

	t, err := template.New(filepath.Base(tmplPath)).Funcs(sharedFuncs()).ParseFiles(files...)
	if err != nil {
		slog.Error("template parse error", "template", tmpl, "error", err)
		http.Error(w, TE(r, "internalError"), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
	if err := t.Execute(w, data); err != nil {
		slog.Error("template execute error", "template", tmpl, "error", err)
	}
}

// getQueryValues is a helper that returns all values for a given key from a
// query parameter map, matching PHP's getQueryValues behaviour — it collects
// ALL values for the specified key, not just the first one.
func getQueryValues(query map[string][]string, key string) []string {
	if vals, ok := query[key]; ok {
		var result []string
		for _, v := range vals {
			if v != "" {
				result = append(result, strings.TrimSpace(v))
			}
		}
		return result
	}
	return nil
}