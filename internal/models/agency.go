package models

import (
	"database/sql"
	"fmt"
	"time"
)

// Agency represents an agency from the agencies table.
type Agency struct {
	ID             int        `json:"id"`
	SysID          string     `json:"sys_id"`
	Name           string     `json:"name"`
	Slug           string     `json:"slug"`
	Email          string     `json:"email"`
	Phone          string     `json:"phone"`
	Logo           *string    `json:"logo,omitempty"`
	Cover          *string    `json:"cover,omitempty"`
	Description    *string    `json:"description,omitempty"`
	Website        *string    `json:"website,omitempty"`
	Address        *string    `json:"address,omitempty"`
	City           *string    `json:"city,omitempty"`
	County         *string    `json:"county,omitempty"`
	Lat            *float64   `json:"lat,omitempty"`
	Lng            *float64   `json:"lng,omitempty"`
	IsVerified     bool       `json:"is_verified"`
	Active         bool       `json:"active"`
	Subscription   string     `json:"subscription"`
	Credits        int        `json:"credits"`
	DefaultLang    string     `json:"default_lang"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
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
	var logo, cover, description, website, address, city, county sql.NullString
	var lat, lng sql.NullFloat64

	err := scanner.Scan(
		&a.ID, &a.SysID, &a.Name, &a.Slug, &a.Email, &a.Phone,
		&logo, &cover, &description, &website, &address, &city, &county,
		&lat, &lng,
		&a.IsVerified, &a.Active, &a.Subscription, &a.Credits, &a.DefaultLang,
		&a.CreatedAt, &a.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scan agency: %w", err)
	}

	if logo.Valid {
		a.Logo = &logo.String
	}
	if cover.Valid {
		a.Cover = &cover.String
	}
	if description.Valid {
		a.Description = &description.String
	}
	if website.Valid {
		a.Website = &website.String
	}
	if address.Valid {
		a.Address = &address.String
	}
	if city.Valid {
		a.City = &city.String
	}
	if county.Valid {
		a.County = &county.String
	}
	if lat.Valid {
		a.Lat = &lat.Float64
	}
	if lng.Valid {
		a.Lng = &lng.Float64
	}

	return a, nil
}

// GetByID retrieves an agency by its primary key.
func (m *AgencyModel) GetByID(id int) (*Agency, error) {
	row := m.DB.QueryRow(
		`SELECT id, sys_id, name, slug, email, phone,
			logo, cover, description, website, address, city, county,
			lat, lng,
			is_verified, active, subscription, credits, default_lang,
			created_at, updated_at
		 FROM agencies WHERE id = $1`, id,
	)
	return scanAgency(row)
}

// GetBySlug retrieves an agency by its slug.
func (m *AgencyModel) GetBySlug(slug string) (*Agency, error) {
	row := m.DB.QueryRow(
		`SELECT id, sys_id, name, slug, email, phone,
			logo, cover, description, website, address, city, county,
			lat, lng,
			is_verified, active, subscription, credits, default_lang,
			created_at, updated_at
		 FROM agencies WHERE slug = $1`, slug,
	)
	return scanAgency(row)
}

// Create inserts a new agency into the database and returns the new agency ID.
func (m *AgencyModel) Create(a *Agency) (int, error) {
	var id int
	err := m.DB.QueryRow(
		`INSERT INTO agencies
			(name, slug, email, phone, logo, cover, description, website,
			 address, city, county, lat, lng, is_verified, active,
			 subscription, credits, default_lang, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8,
		 	$9, $10, $11, $12, $13, $14, $15,
		 	$16, $17, $18, NOW(), NOW())
		 RETURNING id`,
		a.Name, a.Slug, a.Email, a.Phone,
		a.Logo, a.Cover, a.Description, a.Website,
		a.Address, a.City, a.County, a.Lat, a.Lng,
		a.IsVerified, a.Active,
		a.Subscription, a.Credits, a.DefaultLang,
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
			name = $1, slug = $2, email = $3, phone = $4,
			logo = $5, cover = $6, description = $7, website = $8,
			address = $9, city = $10, county = $11,
			lat = $12, lng = $13,
			is_verified = $14, active = $15,
			subscription = $16, credits = $17, default_lang = $18,
			updated_at = NOW()
		 WHERE id = $19`,
		a.Name, a.Slug, a.Email, a.Phone,
		a.Logo, a.Cover, a.Description, a.Website,
		a.Address, a.City, a.County,
		a.Lat, a.Lng,
		a.IsVerified, a.Active,
		a.Subscription, a.Credits, a.DefaultLang,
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
		`SELECT id, sys_id, name, slug, email, phone,
			logo, cover, description, website, address, city, county,
			lat, lng,
			is_verified, active, subscription, credits, default_lang,
			created_at, updated_at
		 FROM agencies WHERE active = true ORDER BY name ASC`,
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
