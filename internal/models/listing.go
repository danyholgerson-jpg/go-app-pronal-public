package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Listing represents a property listing from the listings table.
type Listing struct {
	ID                     int       `json:"id"`
	SysID                  string    `json:"sys_id"`
	Title                  string    `json:"title"`
	TitleEnglish           *string   `json:"title_english,omitempty"`
	TitleItalian           *string   `json:"title_italian,omitempty"`
	Type                   string    `json:"type"`
	OfferType              string    `json:"offer_type"`
	Price                  float64   `json:"price"`
	Currency               string    `json:"currency"`
	Rooms                  int       `json:"rooms"`
	Bathrooms              int       `json:"bathrooms"`
	Area                   int       `json:"area"`
	YearBuilt              *int      `json:"year_built,omitempty"`
	Kati                   *int      `json:"kati,omitempty"`
	Address                string    `json:"address"`
	City                   string    `json:"city"`
	County                 string    `json:"county"`
	Lat                    *float64  `json:"lat,omitempty"`
	Lng                    *float64  `json:"lng,omitempty"`
	Image                  *string   `json:"image,omitempty"`
	Images                 *string   `json:"images,omitempty"`
	Description            *string   `json:"description,omitempty"`
	DescriptionEnglish     *string   `json:"description_english,omitempty"`
	DescriptionItalian     *string   `json:"description_italian,omitempty"`
	TitleAlbanian          *string   `json:"title_albanian,omitempty"`
	DescriptionAlbanian    *string   `json:"description_albanian,omitempty"`
	PrimaryLang            string    `json:"primary_lang"`
	FeatureIDs             *string   `json:"feature_ids,omitempty"`
	IsFeatured             bool      `json:"is_featured"`
	IsNew                  bool      `json:"is_new"`
	PendingCredits         int       `json:"pending_credits"`
	ListedBy               *string   `json:"listed_by,omitempty"`
	Agent                  *string   `json:"agent,omitempty"`
	Responsable            *string   `json:"responsable,omitempty"`
	ResponsableID          *int      `json:"responsable_id,omitempty"`
	Status                 string    `json:"status"`
	Active                 bool      `json:"active"`
	ValidFrom              *string   `json:"valid_from,omitempty"`
	ValidUntil             *string   `json:"valid_until,omitempty"`
	SubscriptionValidUntil *string   `json:"subscription_valid_until,omitempty"`
	ReasonNotAccepted      *string   `json:"reason_not_accepted,omitempty"`
	AuditImages            bool      `json:"audit_images"`
	ShowMobile             bool      `json:"show_mobile"`
	PostViews              int       `json:"post_views"`
	CreatedAt              time.Time `json:"created_at"`
	UpdatedAt              time.Time `json:"updated_at"`
}

// MapPin holds the minimal fields needed for map markers.
type MapPin struct {
	ID    int     `json:"id"`
	Price float64 `json:"price"`
	Lat   float64 `json:"lat"`
	Lng   float64 `json:"lng"`
}

// ListingCard holds only the fields needed for card/grid/list views.
// Significantly smaller than the full Listing struct — reduces column overfetch.
type ListingCard struct {
	ID         int       `json:"id"`
	Title      string    `json:"title"`
	TitleEnglish *string `json:"title_english,omitempty"`
	TitleItalian *string `json:"title_italian,omitempty"`
	TitleAlbanian *string `json:"title_albanian,omitempty"`
	PrimaryLang   string  `json:"primary_lang"`
	Type       string    `json:"type"`
	OfferType  string    `json:"offer_type"`
	Price      float64   `json:"price"`
	Currency   string    `json:"currency"`
	Rooms      int       `json:"rooms"`
	Bathrooms  int       `json:"bathrooms"`
	Area       int       `json:"area"`
	YearBuilt  *int      `json:"year_built,omitempty"`
	Address    string    `json:"address"`
	City       string    `json:"city"`
	County     string    `json:"county"`
	Lat        *float64  `json:"lat,omitempty"`
	Lng        *float64  `json:"lng,omitempty"`
	Image      *string   `json:"image,omitempty"`
	Images     *string   `json:"images,omitempty"`
	IsFeatured bool      `json:"is_featured"`
	IsNew      bool      `json:"is_new"`
	ListedBy   *string   `json:"listed_by,omitempty"`
	Status     string    `json:"status"`
	Active     bool      `json:"active"`
	CreatedAt  time.Time `json:"created_at"`
	Kati       *int      `json:"kati,omitempty"`
}

// ListingModel wraps a *sql.DB for listing database operations.
type ListingModel struct {
	DB *sql.DB
}

// NewListingModel creates a new ListingModel with the given database connection.
func NewListingModel(db *sql.DB) *ListingModel {
	return &ListingModel{DB: db}
}

// BuildListingsQuery builds a parameterised SQL query with all filters,
// matching the PHP api_listings.php buildListingsWhere logic exactly.
// It returns the complete query string and the slice of query arguments.
func (m *ListingModel) BuildListingsQuery(filters map[string][]string, offset, limit int, forMap bool, countOnly bool) (string, []interface{}) {
	var wheres []string
	var args []interface{}
	argIdx := 1

	// ---- Base conditions (always applied, unless _skip_status_filter is set) ----
	skipStatus := false
	if _, ok := filters["_skip_status_filter"]; ok {
		skipStatus = true
	}
	if !skipStatus {
		wheres = append(wheres, "l.status = 'active'")
		wheres = append(wheres, "l.active = true")
	}
	wheres = append(wheres, "(l.subscription_valid_until IS NULL OR l.subscription_valid_until >= CURRENT_DATE)")

	// ---- Search type / Offer type ----
	if vals, ok := filters["search_type"]; ok && len(vals) > 0 && vals[0] != "" {
		// Also check offer_type key
		offerVals := vals
		if ov, ok2 := filters["offer_type"]; ok2 && len(ov) > 0 && ov[0] != "" {
			// Prefer search_type, but also accept offer_type — use the non-empty one
			offerVals = ov
		}
		wheres = append(wheres, fmt.Sprintf("l.offer_type = $%d", argIdx))
		args = append(args, offerVals[0])
		argIdx++
	} else if vals, ok := filters["offer_type"]; ok && len(vals) > 0 && vals[0] != "" {
		wheres = append(wheres, fmt.Sprintf("l.offer_type = $%d", argIdx))
		args = append(args, vals[0])
		argIdx++
	}

	// ---- Latitude / Longitude bounds ----
	if minLat, ok := filters["minLat"]; ok && len(minLat) > 0 && minLat[0] != "" {
		if maxLat, ok2 := filters["maxLat"]; ok2 && len(maxLat) > 0 && maxLat[0] != "" {
			if minLng, ok3 := filters["minLng"]; ok3 && len(minLng) > 0 && minLng[0] != "" {
				if maxLng, ok4 := filters["maxLng"]; ok4 && len(maxLng) > 0 && maxLng[0] != "" {
					wheres = append(wheres, fmt.Sprintf("l.lat BETWEEN $%d AND $%d", argIdx, argIdx+1))
					args = append(args, minLat[0], maxLat[0])
					argIdx += 2
					wheres = append(wheres, fmt.Sprintf("l.lng BETWEEN $%d AND $%d", argIdx, argIdx+1))
					args = append(args, minLng[0], maxLng[0])
					argIdx += 2
				}
			}
		}
	}

	// ---- Area (text fallback: city, county, address) ----
	if vals, ok := filters["area"]; ok && len(vals) > 0 && vals[0] != "" {
		areaVal := "%" + vals[0] + "%"
		wheres = append(wheres, fmt.Sprintf("(l.city ILIKE $%d OR l.county ILIKE $%d OR l.address ILIKE $%d)", argIdx, argIdx+1, argIdx+2))
		args = append(args, areaVal, areaVal, areaVal)
		argIdx += 3
	}

	// ---- Property Type (collect from both "propertyType" and "type" keys, like PHP getQueryValues) ----
	var typeVals []string
	typeVals = append(typeVals, filters["propertyType"]...)
	typeVals = append(typeVals, filters["type"]...)
	// Also check singular "propertyType" value
	if v, ok := filters["propertyType"]; !ok || len(v) == 0 {
		if vt, ok2 := filters["type"]; !ok2 || len(vt) == 0 {
			// Check if there's a single type param
		}
	}
	// Filter out empty strings
	var cleanTypes []string
	for _, t := range typeVals {
		if t != "" {
			cleanTypes = append(cleanTypes, t)
		}
	}
	if len(cleanTypes) > 0 {
		placeholders := make([]string, len(cleanTypes))
		for i, t := range cleanTypes {
			placeholders[i] = fmt.Sprintf("$%d", argIdx)
			args = append(args, t)
			argIdx++
		}
		wheres = append(wheres, fmt.Sprintf("l.type IN (%s)", strings.Join(placeholders, ",")))
	}

	// ---- Min Price ----
	if vals, ok := filters["min_price"]; ok && len(vals) > 0 && vals[0] != "" {
		wheres = append(wheres, fmt.Sprintf("l.price >= $%d", argIdx))
		args = append(args, vals[0])
		argIdx++
	}

	// ---- Max Price ----
	if vals, ok := filters["max_price"]; ok && len(vals) > 0 && vals[0] != "" {
		wheres = append(wheres, fmt.Sprintf("l.price <= $%d", argIdx))
		args = append(args, vals[0])
		argIdx++
	}

	// ---- Bedrooms ----
	if vals, ok := filters["bedrooms"]; ok && len(vals) > 0 && vals[0] != "" {
		wheres = append(wheres, fmt.Sprintf("l.rooms >= $%d", argIdx))
		args = append(args, vals[0])
		argIdx++
	}

	// ---- Bathrooms ----
	if vals, ok := filters["bathrooms"]; ok && len(vals) > 0 && vals[0] != "" {
		wheres = append(wheres, fmt.Sprintf("l.bathrooms >= $%d", argIdx))
		args = append(args, vals[0])
		argIdx++
	}

	// ---- Min Area ----
	if vals, ok := filters["min_area"]; ok && len(vals) > 0 && vals[0] != "" {
		wheres = append(wheres, fmt.Sprintf("l.area >= $%d", argIdx))
		args = append(args, vals[0])
		argIdx++
	}

	// ---- Max Area ----
	if vals, ok := filters["max_area"]; ok && len(vals) > 0 && vals[0] != "" {
		wheres = append(wheres, fmt.Sprintf("l.area <= $%d", argIdx))
		args = append(args, vals[0])
		argIdx++
	}

	// ---- Listed By (owner/agent) ----
	if vals, ok := filters["listed_by"]; ok && len(vals) > 0 && vals[0] != "" {
		wheres = append(wheres, fmt.Sprintf("l.listed_by = $%d", argIdx))
		args = append(args, vals[0])
		argIdx++
	}

	// ---- Is New ----
	if vals, ok := filters["is_new"]; ok && len(vals) > 0 && vals[0] != "" {
		// PHP: is_new = true
		wheres = append(wheres, "l.is_new = true")
	}

	// ---- Date From ----
	if vals, ok := filters["date_from"]; ok && len(vals) > 0 && vals[0] != "" {
		wheres = append(wheres, fmt.Sprintf("DATE(l.created_at) >= $%d", argIdx))
		args = append(args, vals[0])
		argIdx++
	}

	// ---- Date Until ----
	if vals, ok := filters["date_until"]; ok && len(vals) > 0 && vals[0] != "" {
		wheres = append(wheres, fmt.Sprintf("DATE(l.created_at) <= $%d", argIdx))
		args = append(args, vals[0])
		argIdx++
	}

	// ---- Agency ID (subquery via group_members) ----
	if vals, ok := filters["agency_id"]; ok && len(vals) > 0 && vals[0] != "" {
		wheres = append(wheres, fmt.Sprintf(`l.responsable_id IN (
			SELECT gm.user_id FROM group_members gm
			JOIN "groups" g ON g.id = gm.group_id
			WHERE g.agency_id = $%d AND gm.status = 'active'
		)`, argIdx))
		args = append(args, vals[0])
		argIdx++
	}

	// ---- Responsable ID / User ID ----
	if vals, ok := filters["responsable_id"]; ok && len(vals) > 0 && vals[0] != "" {
		wheres = append(wheres, fmt.Sprintf("l.responsable_id = $%d", argIdx))
		args = append(args, vals[0])
		argIdx++
	} else if vals, ok := filters["user_id"]; ok && len(vals) > 0 && vals[0] != "" {
		wheres = append(wheres, fmt.Sprintf("l.responsable_id = $%d", argIdx))
		args = append(args, vals[0])
		argIdx++
	}

	// ---- For map pins: require lat/lng ----
	if forMap {
		wheres = append(wheres, "l.lat IS NOT NULL AND l.lng IS NOT NULL")
	}

	// ---- Build ORDER BY ----
	orderBy := "l.id DESC" // default: newest
	if vals, ok := filters["sort"]; ok && len(vals) > 0 && vals[0] != "" {
		switch vals[0] {
		case "newest":
			orderBy = "l.id DESC"
		case "priceAsc":
			orderBy = "l.price ASC"
		case "priceDesc":
			orderBy = "l.price DESC"
		}
	}

	// ---- Build column selection ----
	var columns string
	if countOnly {
		columns = "COUNT(*) AS total"
	} else if forMap {
		columns = "l.id, l.price, l.lat, l.lng"
	} else {
		columns = `l.id, l.sys_id, l.title, l.title_english, l.title_italian, l.title_albanian,
			l.type, l.offer_type, l.price, l.currency, l.rooms, l.bathrooms,
			l.area, l.year_built, l.kati, l.address, l.city, l.county,
			l.lat, l.lng, l.image, l.images, l.description,
			l.description_english, l.description_italian, l.description_albanian, l.feature_ids,
			l.is_featured, l.is_new, l.pending_credits, l.listed_by, l.agent,
			l.responsable, l.responsable_id, l.status, l.active,
			l.valid_from, l.valid_until, l.subscription_valid_until,
			l.reason_not_accepted, l.audit_images, l.show_mobile, l.post_views,
			l.primary_lang, l.created_at, l.updated_at`
	}

	// ---- Assemble final query ----
	whereClause := strings.Join(wheres, " AND ")

	var query string
	if countOnly {
		query = fmt.Sprintf("SELECT COUNT(*) AS total FROM listings l WHERE %s", whereClause)
	} else {
		query = fmt.Sprintf("SELECT %s FROM listings l WHERE %s ORDER BY %s", columns, whereClause, orderBy)
		if !forMap {
			query += fmt.Sprintf(" OFFSET $%d LIMIT $%d", argIdx, argIdx+1)
			args = append(args, offset, limit)
		}
	}

	return query, args
}

// Search returns a filtered list of listings and the total count.
func (m *ListingModel) Search(ctx context.Context, filters map[string][]string, offset, limit int) ([]Listing, int, error) {
	// Count query
	countQuery, countArgs := m.BuildListingsQuery(filters, 0, 0, false, true)
	var total int
	err := m.DB.QueryRowContext(ctx, countQuery, countArgs...).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("listing count: %w", err)
	}

	if total == 0 {
		return []Listing{}, 0, nil
	}

	// Data query
	dataQuery, dataArgs := m.BuildListingsQuery(filters, offset, limit, false, false)
	rows, err := m.DB.QueryContext(ctx, dataQuery, dataArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing search: %w", err)
	}
	defer rows.Close()

	var listings []Listing
	for rows.Next() {
		var l Listing
		var titleEnglish, titleItalian, titleAlbanian, yearBuilt, kati, lat, lng, image, images sql.NullString
		var description, descriptionEnglish, descriptionItalian, descriptionAlbanian, featureIDs sql.NullString
		var listedBy, agent, responsable, validFrom, validUntil, subValidUntil, reasonNotAccepted sql.NullString
		var responsableID sql.NullInt64

		err := rows.Scan(
			&l.ID, &l.SysID, &l.Title, &titleEnglish, &titleItalian, &titleAlbanian,
			&l.Type, &l.OfferType, &l.Price, &l.Currency, &l.Rooms, &l.Bathrooms,
			&l.Area, &yearBuilt, &kati, &l.Address, &l.City, &l.County,
			&lat, &lng, &image, &images, &description,
			&descriptionEnglish, &descriptionItalian, &descriptionAlbanian, &featureIDs,
			&l.IsFeatured, &l.IsNew, &l.PendingCredits, &listedBy, &agent,
			&responsable, &responsableID, &l.Status, &l.Active,
			&validFrom, &validUntil, &subValidUntil,
			&reasonNotAccepted, &l.AuditImages, &l.ShowMobile, &l.PostViews,
			&l.PrimaryLang, &l.CreatedAt, &l.UpdatedAt,
		)
		if err != nil {
			return nil, 0, fmt.Errorf("scan listing: %w", err)
		}

		if titleEnglish.Valid {
			l.TitleEnglish = &titleEnglish.String
		}
		if titleItalian.Valid {
			l.TitleItalian = &titleItalian.String
		}
		if yearBuilt.Valid {
			v, _ := strconv.Atoi(yearBuilt.String)
			l.YearBuilt = &v
		}
		if kati.Valid {
			v, _ := strconv.Atoi(kati.String)
			l.Kati = &v
		}
		if lat.Valid {
			f, _ := strconv.ParseFloat(lat.String, 64)
			l.Lat = &f
		}
		if lng.Valid {
			f, _ := strconv.ParseFloat(lng.String, 64)
			l.Lng = &f
		}
		if image.Valid {
			l.Image = &image.String
		}
		if images.Valid {
			l.Images = &images.String
		}
		if description.Valid {
			l.Description = &description.String
		}
		if descriptionEnglish.Valid {
			l.DescriptionEnglish = &descriptionEnglish.String
		}
		if descriptionItalian.Valid {
			l.DescriptionItalian = &descriptionItalian.String
		}
		if descriptionAlbanian.Valid {
			l.DescriptionAlbanian = &descriptionAlbanian.String
		}
		if featureIDs.Valid {
			l.FeatureIDs = &featureIDs.String
		}
		if listedBy.Valid {
			l.ListedBy = &listedBy.String
		}
		if agent.Valid {
			l.Agent = &agent.String
		}
		if responsable.Valid {
			l.Responsable = &responsable.String
		}
		if responsableID.Valid {
			v := int(responsableID.Int64)
			l.ResponsableID = &v
		}
		if validFrom.Valid {
			l.ValidFrom = &validFrom.String
		}
		if validUntil.Valid {
			l.ValidUntil = &validUntil.String
		}
		if subValidUntil.Valid {
			l.SubscriptionValidUntil = &subValidUntil.String
		}
		if reasonNotAccepted.Valid {
			l.ReasonNotAccepted = &reasonNotAccepted.String
		}

		listings = append(listings, l)
	}

	if err = rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("listing rows iteration: %w", err)
	}

	if listings == nil {
		listings = []Listing{}
	}

	return listings, total, nil
}

// cardColumns is the column list for card/grid views — a subset of Listing fields.
const cardColumns = `l.id, l.title, l.title_english, l.title_italian, l.type, l.offer_type, l.price, l.currency,
		l.rooms, l.bathrooms, l.area, l.year_built, l.kati, l.address, l.city, l.county,
		l.lat, l.lng, l.image, l.images, l.is_featured, l.is_new, l.listed_by,
		l.status, l.active, l.created_at`

// BuildListingsCardQuery builds a lightweight query returning only card fields.
func (m *ListingModel) BuildListingsCardQuery(filters map[string][]string, offset, limit int) (string, []interface{}) {
	query, args := m.BuildListingsQuery(filters, offset, limit, false, false)
	// Replace the full column list with the lighter card columns
	// The full query is: "SELECT {columns} FROM listings l WHERE ..."
	// We just need to replace the SELECT columns.
	// Find the " FROM " part after the column list.
	startCol := len("SELECT ")
	fromIdx := strings.Index(query, " FROM listings l")
	if fromIdx > startCol {
		return "SELECT " + cardColumns + query[fromIdx:], args
	}
	return query, args
}

// SearchCards returns a lightweight list of listing cards and the total count.
// Uses fewer columns than Search() — suitable for card/grid views.
func (m *ListingModel) SearchCards(ctx context.Context, filters map[string][]string, offset, limit int) ([]ListingCard, int, error) {
	// Count query
	countQuery, countArgs := m.BuildListingsQuery(filters, 0, 0, false, true)
	var total int
	if err := m.DB.QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("listing card count: %w", err)
	}

	if total == 0 {
		return []ListingCard{}, 0, nil
	}

	// Data query with lightweight columns
	dataQuery, dataArgs := m.BuildListingsCardQuery(filters, offset, limit)
	rows, err := m.DB.QueryContext(ctx, dataQuery, dataArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing card search: %w", err)
	}
	defer rows.Close()

	var listings []ListingCard
	for rows.Next() {
		var l ListingCard
		var yearBuilt, kati, lat, lng, image, images sql.NullString
		var listedBy sql.NullString
		var titleEnglish, titleItalian sql.NullString

		if err := rows.Scan(
			&l.ID, &l.Title, &titleEnglish, &titleItalian, &l.Type, &l.OfferType, &l.Price, &l.Currency,
			&l.Rooms, &l.Bathrooms, &l.Area, &yearBuilt, &kati,
			&l.Address, &l.City, &l.County,
			&lat, &lng, &image, &images,
			&l.IsFeatured, &l.IsNew, &listedBy,
			&l.Status, &l.Active, &l.CreatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scan listing card: %w", err)
		}

		if yearBuilt.Valid {
			v, _ := strconv.Atoi(yearBuilt.String)
			l.YearBuilt = &v
		}
		if kati.Valid {
			v, _ := strconv.Atoi(kati.String)
			l.Kati = &v
		}
		if lat.Valid {
			f, _ := strconv.ParseFloat(lat.String, 64)
			l.Lat = &f
		}
		if lng.Valid {
			f, _ := strconv.ParseFloat(lng.String, 64)
			l.Lng = &f
		}
		if image.Valid {
			l.Image = &image.String
		}
		if images.Valid {
			l.Images = &images.String
		}
		if listedBy.Valid {
			l.ListedBy = &listedBy.String
		}
		if titleEnglish.Valid {
			l.TitleEnglish = &titleEnglish.String
		}
		if titleItalian.Valid {
			l.TitleItalian = &titleItalian.String
		}

		listings = append(listings, l)
	}

	if err = rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("listing card rows iteration: %w", err)
	}

	if listings == nil {
		listings = []ListingCard{}
	}

	// Filter out rejected (banned) images from card listings
	if len(listings) > 0 {
		var listingIDs []string
		idSet := make(map[int]bool)
		for _, l := range listings {
			if !idSet[l.ID] {
				idSet[l.ID] = true
				listingIDs = append(listingIDs, strconv.Itoa(l.ID))
			}
		}
		if len(listingIDs) > 0 {
			rejectedQuery := `SELECT listing_id, media_url FROM media_manager WHERE listing_id IN (` +
				strings.Join(listingIDs, ",") + `) AND audit_status = 'rejected'`
			rRows, rErr := m.DB.QueryContext(ctx, rejectedQuery)
			if rErr == nil {
				rejectedByListing := make(map[int][]string)
				for rRows.Next() {
					var lid int
					var mu string
					rRows.Scan(&lid, &mu)
					if mu != "" {
						rejPath := strings.Replace(mu, "media/img/original_img/", "", 1)
						rejectedByListing[lid] = append(rejectedByListing[lid], rejPath)
					}
				}
				rRows.Close()

				if len(rejectedByListing) > 0 {
					for i, l := range listings {
						if rej, ok := rejectedByListing[l.ID]; ok && len(rej) > 0 && l.Images != nil && *l.Images != "" {
							var imageList []string
							if err := json.Unmarshal([]byte(*l.Images), &imageList); err == nil {
								var filtered []string
								for _, img := range imageList {
									isRejected := false
									for _, rp := range rej {
										if img == rp {
											isRejected = true
											break
										}
									}
									if !isRejected {
										filtered = append(filtered, img)
									}
								}
								if len(filtered) > 0 {
									filteredJSON, _ := json.Marshal(filtered)
									filteredStr := string(filteredJSON)
									listings[i].Images = &filteredStr
									// If primary image is rejected, auto-fallback to first approved image
									if l.Image != nil && *l.Image != "" {
										isRejectedPrimary := false
										for _, rp := range rej {
											if *l.Image == rp {
												isRejectedPrimary = true
												break
											}
										}
										if isRejectedPrimary && len(filtered) > 0 {
											listings[i].Image = &filtered[0]
										}
									}
								} else {
									listings[i].Images = nil
								}
							}
						}
					}
				}
			}
		}
	}

	return listings, total, nil
}

// Count returns only the total count of matching listings without selecting any data.
func (m *ListingModel) Count(ctx context.Context, filters map[string][]string) (int, error) {
	query, args := m.BuildListingsQuery(filters, 0, 0, false, true)
	var total int
	if err := m.DB.QueryRowContext(ctx, query, args...).Scan(&total); err != nil {
		return 0, fmt.Errorf("listing count: %w", err)
	}
	return total, nil
}

// GetMapPins returns map pin data for listings matching the given filters.
func (m *ListingModel) GetMapPins(ctx context.Context, filters map[string][]string) ([]MapPin, error) {
	query, args := m.BuildListingsQuery(filters, 0, 0, true, false)
	rows, err := m.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("map pins query: %w", err)
	}
	defer rows.Close()

	var pins []MapPin
	for rows.Next() {
		var p MapPin
		if err := rows.Scan(&p.ID, &p.Price, &p.Lat, &p.Lng); err != nil {
			return nil, fmt.Errorf("scan map pin: %w", err)
		}
		pins = append(pins, p)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("map pins rows: %w", err)
	}
	if pins == nil {
		pins = []MapPin{}
	}
	return pins, nil
}

// GetByID retrieves a single listing by its primary key.
func (m *ListingModel) GetByID(ctx context.Context, id int) (*Listing, error) {
	query := `SELECT l.id, l.sys_id, l.title, l.title_english, l.title_italian, l.title_albanian,
		l.type, l.offer_type, l.price, l.currency, l.rooms, l.bathrooms,
		l.area, l.year_built, l.kati, l.address, l.city, l.county,
		l.lat, l.lng, l.image, l.images, l.description,
		l.description_english, l.description_italian, l.description_albanian, l.feature_ids,
		l.is_featured, l.is_new, l.pending_credits, l.listed_by, l.agent,
		l.responsable, l.responsable_id, l.status, l.active,
		l.valid_from, l.valid_until, l.subscription_valid_until,
		l.reason_not_accepted, l.audit_images, l.show_mobile, l.post_views,
		l.primary_lang, l.created_at, l.updated_at
		FROM listings l WHERE l.id = $1`

	var l Listing
	var titleEnglish, titleItalian, titleAlbanian, yearBuilt, kati, lat, lng, image, images sql.NullString
	var description, descriptionEnglish, descriptionItalian, descriptionAlbanian, featureIDs sql.NullString
	var listedBy, agent, responsable, validFrom, validUntil, subValidUntil, reasonNotAccepted sql.NullString
	var responsableID sql.NullInt64

	err := m.DB.QueryRowContext(ctx, query, id).Scan(
		&l.ID, &l.SysID, &l.Title, &titleEnglish, &titleItalian, &titleAlbanian,
		&l.Type, &l.OfferType, &l.Price, &l.Currency, &l.Rooms, &l.Bathrooms,
		&l.Area, &yearBuilt, &kati, &l.Address, &l.City, &l.County,
		&lat, &lng, &image, &images, &description,
		&descriptionEnglish, &descriptionItalian, &descriptionAlbanian, &featureIDs,
		&l.IsFeatured, &l.IsNew, &l.PendingCredits, &listedBy, &agent,
		&responsable, &responsableID, &l.Status, &l.Active,
		&validFrom, &validUntil, &subValidUntil,
		&reasonNotAccepted, &l.AuditImages, &l.ShowMobile, &l.PostViews,
		&l.PrimaryLang, &l.CreatedAt, &l.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get listing by id: %w", err)
	}

	if titleEnglish.Valid {
		l.TitleEnglish = &titleEnglish.String
	}
	if titleItalian.Valid {
		l.TitleItalian = &titleItalian.String
	}
	if yearBuilt.Valid {
		v, _ := strconv.Atoi(yearBuilt.String)
		l.YearBuilt = &v
	}
	if kati.Valid {
		v, _ := strconv.Atoi(kati.String)
		l.Kati = &v
	}
	if lat.Valid {
		f, _ := strconv.ParseFloat(lat.String, 64)
		l.Lat = &f
	}
	if lng.Valid {
		f, _ := strconv.ParseFloat(lng.String, 64)
		l.Lng = &f
	}
	if image.Valid {
		l.Image = &image.String
	}
	if images.Valid {
		l.Images = &images.String
	}
	if description.Valid {
		l.Description = &description.String
	}
	if descriptionEnglish.Valid {
		l.DescriptionEnglish = &descriptionEnglish.String
	}
	if descriptionItalian.Valid {
		l.DescriptionItalian = &descriptionItalian.String
	}
	if featureIDs.Valid {
		l.FeatureIDs = &featureIDs.String
	}
	if listedBy.Valid {
		l.ListedBy = &listedBy.String
	}
	if agent.Valid {
		l.Agent = &agent.String
	}
	if responsable.Valid {
		l.Responsable = &responsable.String
	}
	if responsableID.Valid {
		v := int(responsableID.Int64)
		l.ResponsableID = &v
	}
	if validFrom.Valid {
		l.ValidFrom = &validFrom.String
	}
	if validUntil.Valid {
		l.ValidUntil = &validUntil.String
	}
	if subValidUntil.Valid {
		l.SubscriptionValidUntil = &subValidUntil.String
	}
	if reasonNotAccepted.Valid {
		l.ReasonNotAccepted = &reasonNotAccepted.String
	}

	return &l, nil
}

// Create inserts a new listing and returns its ID.
func (m *ListingModel) Create(ctx context.Context, l *Listing) (int, error) {
	var id int
	err := m.DB.QueryRowContext(ctx,
		`INSERT INTO listings (
			title, title_english, title_italian, title_albanian, type, offer_type, price, currency,
			rooms, bathrooms, area, year_built, kati,
			address, city, county, lat, lng,
			image, images, description, description_english, description_italian, description_albanian,
			feature_ids, is_featured, is_new, listed_by, responsable, responsable_id,
			status, active, audit_images, show_mobile, pending_credits, primary_lang, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8,
			$9, $10, $11, $12, $13,
			$14, $15, $16, $17, $18,
			$19, $20, $21, $22, $23, $24,
			$25, $26, $27, $28, $29, $30,
			$31, $32, $33, $34, $35, $36, NOW(), NOW()
		) RETURNING id`,
		l.Title, l.TitleEnglish, l.TitleItalian, l.TitleAlbanian, l.Type, l.OfferType, l.Price, l.Currency,
		l.Rooms, l.Bathrooms, l.Area, l.YearBuilt, l.Kati,
		l.Address, l.City, l.County, l.Lat, l.Lng,
		l.Image, l.Images, l.Description, l.DescriptionEnglish, l.DescriptionItalian, l.DescriptionAlbanian,
		l.FeatureIDs, l.IsFeatured, l.IsNew, l.ListedBy, l.Responsable, l.ResponsableID,
		l.Status, l.Active, l.AuditImages, l.ShowMobile, l.PendingCredits, l.PrimaryLang,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("create listing: %w", err)
	}
	return id, nil
}

// Update modifies an existing listing.
func (m *ListingModel) Update(ctx context.Context, l *Listing) error {
	_, err := m.DB.ExecContext(ctx,
		`UPDATE listings SET
			title = $1, type = $2, offer_type = $3, price = $4, currency = $5,
			rooms = $6, bathrooms = $7, area = $8, address = $9,
			city = $10, county = $11, lat = $12, lng = $13,
			image = $14, images = $15, description = $16,
			title_english = $17, title_italian = $18, title_albanian = $19,
			description_english = $20, description_italian = $21, description_albanian = $22,
			year_built = $23, kati = $24, feature_ids = $25,
			is_featured = $26, show_mobile = $27,
			status = $28, pending_credits = $29, primary_lang = $30,
			updated_at = NOW()
		 WHERE id = $31`,
		l.Title, l.Type, l.OfferType, l.Price, l.Currency,
		l.Rooms, l.Bathrooms, l.Area, l.Address,
		l.City, l.County, l.Lat, l.Lng,
		l.Image, l.Images, l.Description,
		l.TitleEnglish, l.TitleItalian, l.TitleAlbanian,
		l.DescriptionEnglish, l.DescriptionItalian, l.DescriptionAlbanian,
		l.YearBuilt, l.Kati, l.FeatureIDs,
		l.IsFeatured, l.ShowMobile,
		l.Status, l.PendingCredits, l.PrimaryLang,
		l.ID,
	)
	if err != nil {
		return fmt.Errorf("update listing: %w", err)
	}
	return nil
}

// Delete removes a listing by ID and its associated favorites.
func (m *ListingModel) Delete(ctx context.Context, id int) error {
	// Delete associated favorites first
	if _, err := m.DB.ExecContext(ctx, `DELETE FROM favorites WHERE listing_id = $1`, id); err != nil {
		return fmt.Errorf("delete listing favorites: %w", err)
	}

	_, err := m.DB.ExecContext(ctx, `DELETE FROM listings WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete listing: %w", err)
	}
	return nil
}

// Feature represents a property feature from the features table.
type Feature struct {
	ID     int
	Name   string // Albanian (always populated)
	NameEN string // English
	NameIT string // Italian
}

// NameForLang returns the feature name for the given language code.
func (f Feature) NameForLang(lang string) string {
	switch lang {
	case "en":
		if f.NameEN != "" {
			return f.NameEN
		}
	case "it":
		if f.NameIT != "" {
			return f.NameIT
		}
	}
	return f.Name // default Albanian
}

// GetFeatures returns all active features ordered by name.
func (m *ListingModel) GetFeatures(ctx context.Context) ([]Feature, error) {
	rows, err := m.DB.QueryContext(ctx, `SELECT id, name FROM features ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("get features: %w", err)
	}
	defer rows.Close()

	var features []Feature
	for rows.Next() {
		var f Feature
		if err := rows.Scan(&f.ID, &f.Name); err != nil {
			return nil, fmt.Errorf("scan feature: %w", err)
		}
		features = append(features, f)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("features rows: %w", err)
	}
	if features == nil {
		features = []Feature{}
	}
	return features, nil
}

// GetFeaturesByIDs returns features matching the given IDs.
func (m *ListingModel) GetFeaturesByIDs(ctx context.Context, ids []int) ([]Feature, error) {
	if len(ids) == 0 {
		return []Feature{}, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]interface{}, len(ids))
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	query := fmt.Sprintf(`SELECT id, name FROM features WHERE id IN (%s) ORDER BY id`, strings.Join(placeholders, ","))
	rows, err := m.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get features by ids: %w", err)
	}
	defer rows.Close()

	var features []Feature
	for rows.Next() {
		var f Feature
		if err := rows.Scan(&f.ID, &f.Name); err != nil {
			return nil, fmt.Errorf("scan feature: %w", err)
		}
		features = append(features, f)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("features rows: %w", err)
	}
	if features == nil {
		features = []Feature{}
	}
	return features, nil
}

// GetFeaturesForPropertyType returns features valid for a given property type,
// ordered by display_order. Used to populate the create/edit post feature grid.
func (m *ListingModel) GetFeaturesForPropertyType(ctx context.Context, propertyType string) ([]Feature, error) {
	rows, err := m.DB.QueryContext(ctx, `
		SELECT feature_id, name, name_en, name_it
		FROM property_type_features
		WHERE property_type = $1
		ORDER BY display_order ASC, feature_id ASC
	`, propertyType)
	if err != nil {
		return nil, fmt.Errorf("get features for property type %q: %w", propertyType, err)
	}
	defer rows.Close()

	var features []Feature
	for rows.Next() {
		var f Feature
		if err := rows.Scan(&f.ID, &f.Name, &f.NameEN, &f.NameIT); err != nil {
			return nil, fmt.Errorf("scan feature: %w", err)
		}
		features = append(features, f)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("features rows: %w", err)
	}
	if features == nil {
		features = []Feature{}
	}
	return features, nil
}

// GetFeaturesByIDsAndType returns features matching the given IDs for a property type,
// with multilingual names. Used on the property detail page.
func (m *ListingModel) GetFeaturesByIDsAndType(ctx context.Context, ids []int, propertyType string) ([]Feature, error) {
	if len(ids) == 0 {
		return []Feature{}, nil
	}

	placeholders := make([]string, len(ids))
	args := make([]interface{}, len(ids)+1)
	args[0] = propertyType
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+2)
		args[i+1] = id
	}

	query := fmt.Sprintf(`
		SELECT feature_id, name, name_en, name_it
		FROM property_type_features
		WHERE property_type = $1
		  AND feature_id IN (%s)
		ORDER BY display_order ASC
	`, strings.Join(placeholders, ","))

	rows, err := m.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get features by ids and type: %w", err)
	}
	defer rows.Close()

	var features []Feature
	for rows.Next() {
		var f Feature
		if err := rows.Scan(&f.ID, &f.Name, &f.NameEN, &f.NameIT); err != nil {
			return nil, fmt.Errorf("scan feature: %w", err)
		}
		features = append(features, f)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("features rows: %w", err)
	}
	if features == nil {
		features = []Feature{}
	}
	return features, nil
}

// formatFloat is a helper to safely convert a nullable decimal string from the
// database (pq returns DECIMAL as string) to a float64.
func formatFloat(s string) (float64, error) {
	if s == "" {
		return 0, nil
	}
	return strconv.ParseFloat(s, 64)
}

// ParseFloat safely parses a string to float64.
func ParseFloat(s string) float64 {
	if s == "" {
		return 0
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	// Handle NaN and Inf
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}
