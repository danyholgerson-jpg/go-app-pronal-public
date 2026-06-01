package models

import (
	"database/sql"
	"fmt"
	"time"
)

// Agency represents an agency from the agencies table.
type Agency struct {
	ID                  int        `json:"id"`
	SysID               string     `json:"sys_id"`
	Name                string     `json:"name"`
	DescriptionEn       *string    `json:"description_en,omitempty"`
	DescriptionAl       *string    `json:"description_al,omitempty"`
	DescriptionIt       *string    `json:"description_it,omitempty"`
	AgencyProfileImageID *string   `json:"agency_profile_image_id,omitempty"`
	Address             string     `json:"address"`
	City                string     `json:"city"`
	County              string     `json:"county"`
	Lat                 *float64   `json:"lat,omitempty"`
	Lng                 *float64   `json:"lng,omitempty"`
	Phone               *string    `json:"phone,omitempty"`
	Website             *string    `json:"website,omitempty"`
	Email               string     `json:"email"`
	EmailVerified       bool       `json:"email_verified"`
	AgencyManagerID     *int       `json:"agency_manager_id,omitempty"`
	SubscriptionValidUntil *string `json:"subscription_valid_until,omitempty"`
	IsActive            bool       `json:"is_active"`
	Facebook            *string    `json:"facebook,omitempty"`
	Instagram           *string    `json:"instagram,omitempty"`
	Twitter             *string    `json:"twitter,omitempty"`
	Linkedin            *string    `json:"linkedin,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

// AgencyModel wraps a *sql.DB for agency database operations.
type AgencyModel struct {
	DB *sql.DB
}

// NewAgencyModel creates a new AgencyModel with the given database connection.
func NewAgencyModel(db *sql.DB) *AgencyModel {
	return &AgencyModel{DB: db}
}

// scanAgency scans a row into an Agency struct.
func scanAgency(scanner interface {
	Scan(dest ...interface{}) error
}) (*Agency, error) {
	a := &Agency{}
	var descEn, descAl, descIt, profileImgID sql.NullString
	var lat, lng sql.NullFloat64
	var phone, website sql.NullString
	var fb, ig, tw, li sql.NullString
	var mgrID sql.NullInt64
	var subValidUntil sql.NullString

	err := scanner.Scan(
		&a.ID, &a.SysID, &a.Name,
		&descEn, &descAl, &descIt,
		&profileImgID,
		&a.Address, &a.City, &a.County,
		&lat, &lng,
		&phone, &website,
		&a.Email, &a.EmailVerified,
		&mgrID,
		&subValidUntil,
		&a.IsActive,
		&fb, &ig, &tw, &li,
		&a.CreatedAt, &a.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scan agency: %w", err)
	}

	if descEn.Valid { a.DescriptionEn = &descEn.String }
	if descAl.Valid { a.DescriptionAl = &descAl.String }
	if descIt.Valid { a.DescriptionIt = &descIt.String }
	if profileImgID.Valid { a.AgencyProfileImageID = &profileImgID.String }
	if lat.Valid { a.Lat = &lat.Float64 }
	if lng.Valid { a.Lng = &lng.Float64 }
	if phone.Valid { a.Phone = &phone.String }
	if website.Valid { a.Website = &website.String }
	if mgrID.Valid { id := int(mgrID.Int64); a.AgencyManagerID = &id }
	if subValidUntil.Valid { a.SubscriptionValidUntil = &subValidUntil.String }
	if fb.Valid { a.Facebook = &fb.String }
	if ig.Valid { a.Instagram = &ig.String }
	if tw.Valid { a.Twitter = &tw.String }
	if li.Valid { a.Linkedin = &li.String }

	return a, nil
}

// GetByID retrieves an agency by its primary key.
func (m *AgencyModel) GetByID(id int) (*Agency, error) {
	row := m.DB.QueryRow(
		`SELECT id, sys_id, name,
			description_en, description_al, description_it,
			agency_profile_image_id,
			address, city, county,
			lat, lng,
			phone, website,
			email, email_verified,
			agency_manager_id,
			subscription_valid_until::text,
			is_active,
			facebook, instagram, twitter, linkedin,
			created_at, updated_at
		 FROM agencies WHERE id = $1`, id,
	)
	return scanAgency(row)
}

// Create inserts a new agency into the database and returns the new agency ID.
func (m *AgencyModel) Create(a *Agency) (int, error) {
	var id int
	err := m.DB.QueryRow(
		`INSERT INTO agencies
			(name, description_en, description_al, description_it,
			 agency_profile_image_id, address, city, county,
			 lat, lng, phone, website, email,
			 agency_manager_id, is_active,
			 facebook, instagram, twitter, linkedin,
			 created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8,
		 	 $9, $10, $11, $12, $13, $14, $15,
		 	 $16, $17, $18, $19, NOW(), NOW())
		 RETURNING id`,
		a.Name,
		a.DescriptionEn, a.DescriptionAl, a.DescriptionIt,
		a.AgencyProfileImageID, a.Address, a.City, a.County,
		a.Lat, a.Lng, a.Phone, a.Website, a.Email,
		a.AgencyManagerID, a.IsActive,
		a.Facebook, a.Instagram, a.Twitter, a.Linkedin,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("create agency: %w", err)
	}
	return id, nil
}

// Update modifies an existing agency.
func (m *AgencyModel) Update(a *Agency) error {
	_, err := m.DB.Exec(
		`UPDATE agencies SET
			name = $1,
			description_en = $2, description_al = $3, description_it = $4,
			agency_profile_image_id = $5,
			address = $6, city = $7, county = $8,
			lat = $9, lng = $10,
			phone = $11, website = $12, email = $13,
			agency_manager_id = $14, is_active = $15,
			facebook = $16, instagram = $17, twitter = $18, linkedin = $19,
			updated_at = NOW()
		 WHERE id = $20`,
		a.Name,
		a.DescriptionEn, a.DescriptionAl, a.DescriptionIt,
		a.AgencyProfileImageID,
		a.Address, a.City, a.County,
		a.Lat, a.Lng,
		a.Phone, a.Website, a.Email,
		a.AgencyManagerID, a.IsActive,
		a.Facebook, a.Instagram, a.Twitter, a.Linkedin,
		a.ID,
	)
	if err != nil {
		return fmt.Errorf("update agency: %w", err)
	}
	return nil
}

// Delete removes an agency by ID.
func (m *AgencyModel) Delete(id int) error {
	_, err := m.DB.Exec(`DELETE FROM agencies WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete agency: %w", err)
	}
	return nil
}

// List returns all active agencies.
func (m *AgencyModel) List() ([]Agency, error) {
	rows, err := m.DB.Query(
		`SELECT id, sys_id, name,
			description_en, description_al, description_it,
			agency_profile_image_id,
			address, city, county,
			lat, lng,
			phone, website,
			email, email_verified,
			agency_manager_id,
			subscription_valid_until::text,
			is_active,
			facebook, instagram, twitter, linkedin,
			created_at, updated_at
		 FROM agencies WHERE is_active = true ORDER BY name ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list agencies: %w", err)
	}
	defer rows.Close()

	var agencies []Agency
	for rows.Next() {
		a, err := scanAgency(rows)
		if err != nil {
			return nil, fmt.Errorf("scan agency row: %w", err)
		}
		agencies = append(agencies, *a)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("agencies rows: %w", err)
	}
	if agencies == nil {
		agencies = []Agency{}
	}
	return agencies, nil
}
