package models

import (
	"context"
	"database/sql"
	"fmt"
)

// Favorite represents a saved favorite listing for a user.
type Favorite struct {
	ID        int    `json:"id"`
	UserID    int    `json:"user_id"`
	ListingID int    `json:"listing_id"`
	CreatedAt string `json:"created_at"`
}

// FavoriteModel handles favorite operations.
type FavoriteModel struct {
	DB *sql.DB
}

// NewFavoriteModel creates a new FavoriteModel.
func NewFavoriteModel(db *sql.DB) *FavoriteModel {
	return &FavoriteModel{DB: db}
}

// Add inserts a favorite record.
func (m *FavoriteModel) Add(ctx context.Context, userID, listingID int) error {
	_, err := m.DB.ExecContext(ctx,
		`INSERT INTO favorites (user_id, listing_id) VALUES ($1, $2)
		 ON CONFLICT (user_id, listing_id) DO NOTHING`,
		userID, listingID,
	)
	return err
}

// Remove deletes a favorite record.
func (m *FavoriteModel) Remove(ctx context.Context, userID, listingID int) error {
	_, err := m.DB.ExecContext(ctx,
		`DELETE FROM favorites WHERE user_id = $1 AND listing_id = $2`,
		userID, listingID,
	)
	return err
}

// IsFavorited checks if a listing is favorited by a user.
func (m *FavoriteModel) IsFavorited(ctx context.Context, userID, listingID int) (bool, error) {
	var count int
	err := m.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM favorites WHERE user_id = $1 AND listing_id = $2`,
		userID, listingID,
	).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// GetByUser returns all favorites for a user with listing data.
func (m *FavoriteModel) GetByUser(ctx context.Context, userID int) ([]Listing, error) {
	rows, err := m.DB.QueryContext(ctx,
		`SELECT l.id, l.sys_id, l.title, l.title_english, l.title_italian,
			l.type, l.offer_type, l.price, l.currency, l.rooms, l.bathrooms,
			l.area, l.year_built, l.kati, l.address, l.city, l.county,
			l.lat, l.lng, l.image, l.images, l.description,
			l.description_english, l.description_italian, l.feature_ids,
			l.is_featured, l.is_new, l.pending_credits, l.listed_by, l.agent,
			l.responsable, l.responsable_id, l.status, l.active,
			l.valid_from, l.valid_until, l.subscription_valid_until,
			l.reason_not_accepted, l.audit_images, l.show_mobile, l.post_views,
			l.created_at, l.updated_at
		 FROM listings l
		 JOIN favorites f ON f.listing_id = l.id
		 WHERE f.user_id = $1
		 ORDER BY f.created_at DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("get favorites: %w", err)
	}
	defer rows.Close()

	var listings []Listing
	for rows.Next() {
		var l Listing
		var img, imgs, desc, descEn, descIt, featureIDs sql.NullString
		var listedBy, agent, responsable sql.NullString
		var responsableID sql.NullInt64
		var validFrom, validUntil, subValidUntil, reasonNotAccepted sql.NullString
		var auditImages sql.NullBool

		err := rows.Scan(
			&l.ID, &l.SysID, &l.Title, &l.TitleEnglish, &l.TitleItalian,
			&l.Type, &l.OfferType, &l.Price, &l.Currency, &l.Rooms, &l.Bathrooms,
			&l.Area, &l.YearBuilt, &l.Kati, &l.Address, &l.City, &l.County,
			&l.Lat, &l.Lng, &img, &imgs, &desc, &descEn, &descIt, &featureIDs,
			&l.IsFeatured, &l.IsNew, &l.PendingCredits, &listedBy, &agent,
			&responsable, &responsableID, &l.Status, &l.Active,
			&validFrom, &validUntil, &subValidUntil, &reasonNotAccepted,
			&auditImages, &l.ShowMobile, &l.PostViews, &l.CreatedAt, &l.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan favorite listing: %w", err)
		}

		if img.Valid {
			l.Image = &img.String
		}
		if imgs.Valid {
			l.Images = &imgs.String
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
			id := int(responsableID.Int64)
			l.ResponsableID = &id
		}

		listings = append(listings, l)
	}

	return listings, rows.Err()
}

// GetIDs returns all listing IDs favorited by a user.
func (m *FavoriteModel) GetIDs(ctx context.Context, userID int) ([]int, error) {
	rows, err := m.DB.QueryContext(ctx,
		`SELECT listing_id FROM favorites WHERE user_id = $1 ORDER BY created_at DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
