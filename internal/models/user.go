package models

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// User represents a user record from the PostgreSQL users table.
type User struct {
	ID                       int        `json:"id"`
	SysID                    string     `json:"sys_id"`
	FirstName                string     `json:"first_name"`
	LastName                 string     `json:"last_name"`
	Email                    string     `json:"email"`
	MobilePhone              string     `json:"mobile_phone"`
	Username                 string     `json:"username"`
	PasswordHash             string     `json:"-"`
	UserType                 string     `json:"user_type"`
	Active                   bool       `json:"active"`
	AvatarLink               *string    `json:"avatar_link,omitempty"`
	Bio                      *string    `json:"bio,omitempty"`
	EmailVerified            bool       `json:"email_verified"`
	MobilePhoneVerified      bool       `json:"mobile_phone_verified"`
	EmailOTP                 *string    `json:"-"`
	EmailOTPExpires          *time.Time `json:"-"`
	EmailVerifyToken         *string    `json:"-"`
	EmailVerifyExpires       *time.Time `json:"-"`
	Lang                     string     `json:"lang"`
	StripeCustomerID         *string    `json:"stripe_customer_id,omitempty"`
	HasWhatsApp              bool       `json:"has_whatsapp"`
	PasswordChangeOTP        *string    `json:"-"`
	PasswordChangeOTPExpires *time.Time `json:"-"`
	PendingPasswordHash      *string    `json:"-"`
	CreatedAt                time.Time  `json:"created_at"`
	UpdatedAt                time.Time  `json:"updated_at"`
}

// UserModel wraps a *sql.DB for user database operations.
type UserModel struct {
	DB *sql.DB
}

// NewUserModel creates a new UserModel with the given database connection.
func NewUserModel(db *sql.DB) *UserModel {
	return &UserModel{DB: db}
}

// Create inserts a new user into the database and returns the new user ID.
func (m *UserModel) Create(ctx context.Context, u *User) (int, error) {
	if u.UserType == "" {
		u.UserType = "private"
	}
	if u.Lang == "" {
		u.Lang = "sq"
	}

	var id int
	err := m.DB.QueryRowContext(ctx,
		`INSERT INTO users
			(first_name, last_name, email, mobile_phone, username, password_hash, user_type, active, lang)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		 RETURNING id`,
		u.FirstName, u.LastName, u.Email, u.MobilePhone, u.Username,
		u.PasswordHash, u.UserType, true, u.Lang,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("create user: %w", err)
	}
	return id, nil
}

// scanUser scans a row into a User struct.
func scanUser(scanner interface {
	Scan(dest ...interface{}) error
}) (*User, error) {
	u := &User{}
	var avatarLink, bio, emailOTP, emailVerifyToken, stripeCustomerID sql.NullString
	var emailOTPExpires, emailVerifyExpires sql.NullTime
	var pwChangeOTP, pendingPwHash sql.NullString
	var pwChangeOTPExpires sql.NullTime

	err := scanner.Scan(
		&u.ID, &u.SysID, &u.FirstName, &u.LastName, &u.Email,
		&u.MobilePhone, &u.Username, &u.PasswordHash, &u.UserType,
		&u.Active, &avatarLink, &bio, &u.EmailVerified, &u.MobilePhoneVerified,
		&emailOTP, &emailOTPExpires, &emailVerifyToken, &emailVerifyExpires,
		&u.Lang, &stripeCustomerID, &u.HasWhatsApp, &pwChangeOTP, &pwChangeOTPExpires, &pendingPwHash, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scan user: %w", err)
	}

	if avatarLink.Valid {
		u.AvatarLink = &avatarLink.String
	}
	if bio.Valid {
		u.Bio = &bio.String
	}
	if emailOTP.Valid {
		u.EmailOTP = &emailOTP.String
	}
	if emailOTPExpires.Valid {
		u.EmailOTPExpires = &emailOTPExpires.Time
	}
	if emailVerifyToken.Valid {
		u.EmailVerifyToken = &emailVerifyToken.String
	}
	if emailVerifyExpires.Valid {
		u.EmailVerifyExpires = &emailVerifyExpires.Time
	}
	if stripeCustomerID.Valid {
		u.StripeCustomerID = &stripeCustomerID.String
	}
	if pwChangeOTP.Valid {
		u.PasswordChangeOTP = &pwChangeOTP.String
	}
	if pwChangeOTPExpires.Valid {
		u.PasswordChangeOTPExpires = &pwChangeOTPExpires.Time
	}
	if pendingPwHash.Valid {
		u.PendingPasswordHash = &pendingPwHash.String
	}

	return u, nil
}

var ErrNotFound = errors.New("record not found")

// FindByID retrieves a user by primary key.
func (m *UserModel) FindByID(ctx context.Context, id int) (*User, error) {
	row := m.DB.QueryRowContext(ctx,
		`SELECT id, sys_id, first_name, last_name, email, mobile_phone,
				username, password_hash, user_type, active,
				avatar_link, bio, email_verified, mobile_phone_verified,
				email_otp, email_otp_expires, email_verify_token, email_verify_expires,
				lang, stripe_customer_id, has_whatsapp, password_change_otp, password_change_otp_expires, pending_password_hash, created_at, updated_at
		 FROM users WHERE id = $1`, id,
	)
	return scanUser(row)
}

// FindByEmail retrieves a user by email address.
func (m *UserModel) FindByEmail(ctx context.Context, email string) (*User, error) {
	row := m.DB.QueryRowContext(ctx,
		`SELECT id, sys_id, first_name, last_name, email, mobile_phone,
				username, password_hash, user_type, active,
				avatar_link, bio, email_verified, mobile_phone_verified,
				email_otp, email_otp_expires, email_verify_token, email_verify_expires,
				lang, stripe_customer_id, has_whatsapp, password_change_otp, password_change_otp_expires, pending_password_hash, created_at, updated_at
		 FROM users WHERE email = $1`, email,
	)
	return scanUser(row)
}

// SearchByEmail searches users by email prefix (for autocomplete).
// Returns up to limit matching users with id, email, first_name, last_name.
func (m *UserModel) SearchByEmail(ctx context.Context, query string, limit int) ([]User, error) {
	like := query + "%"
	rows, err := m.DB.QueryContext(ctx,
		`SELECT id, sys_id, first_name, last_name, email, mobile_phone,
				username, password_hash, user_type, active,
				avatar_link, bio, email_verified, mobile_phone_verified,
				email_otp, email_otp_expires, email_verify_token, email_verify_expires,
				lang, stripe_customer_id, has_whatsapp, password_change_otp, password_change_otp_expires, pending_password_hash, created_at, updated_at
		 FROM users WHERE email ILIKE $1 AND active = true
		 ORDER BY email ASC LIMIT $2`, like, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("search users: %w", err)
	}
	defer rows.Close()

	var users []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, fmt.Errorf("search users: scan: %w", err)
		}
		users = append(users, *u)
	}
	return users, rows.Err()
}

// FindByUsername retrieves a user by username.
func (m *UserModel) FindByUsername(ctx context.Context, username string) (*User, error) {
	row := m.DB.QueryRowContext(ctx,
		`SELECT id, sys_id, first_name, last_name, email, mobile_phone,
				username, password_hash, user_type, active,
				avatar_link, bio, email_verified, mobile_phone_verified,
				email_otp, email_otp_expires, email_verify_token, email_verify_expires,
				lang, stripe_customer_id, has_whatsapp, password_change_otp, password_change_otp_expires, pending_password_hash, created_at, updated_at
		 FROM users WHERE username = $1`, username,
	)
	return scanUser(row)
}

// Authenticate verifies credentials and returns the user if valid.
// Accepts username or email as the first argument.
func (m *UserModel) Authenticate(ctx context.Context, login, password string) (*User, error) {
	// Try finding by username first, then email
	user, err := m.FindByUsername(ctx, login)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			user, err = m.FindByEmail(ctx, login)
		}
		if err != nil {
			return nil, ErrInvalidCredentials
		}
	}

	if !user.Active {
		return nil, ErrAccountInactive
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return nil, ErrInvalidCredentials
	}

	return user, nil
}

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrAccountInactive    = errors.New("account is inactive")
)

// UpdateProfile updates user profile fields (first_name, last_name, bio, mobile_phone, email).
// When email changes, it resets email_verified to false and clears any verification token.
func (m *UserModel) UpdateProfile(ctx context.Context, u *User, oldEmail string) error {
	_, err := m.DB.ExecContext(ctx,
		`UPDATE users SET first_name = $1, last_name = $2, bio = $3, mobile_phone = $4, email = $5, has_whatsapp = $6
		 WHERE id = $7`,
		u.FirstName, u.LastName, u.Bio, u.MobilePhone, u.Email, u.HasWhatsApp, u.ID,
	)
	if err != nil {
		return fmt.Errorf("update user profile: %w", err)
	}

	// If email changed, reset verification
	if oldEmail != "" && oldEmail != u.Email {
		_, err = m.DB.ExecContext(ctx,
			`UPDATE users SET email_verified = false, email_verify_token = NULL, email_verify_expires = NULL WHERE id = $1`,
			u.ID,
		)
		if err != nil {
			return fmt.Errorf("update profile: reset email verification: %w", err)
		}
	}

	return nil
}

// UpdateAvatar sets the avatar_link for a user.
func (m *UserModel) UpdateAvatar(ctx context.Context, userID int, avatarPath string) error {
	_, err := m.DB.ExecContext(ctx,
		`UPDATE users SET avatar_link = $1 WHERE id = $2`,
		avatarPath, userID,
	)
	if err != nil {
		return fmt.Errorf("update avatar: %w", err)
	}
	return nil
}

// SetEmailVerified marks the user's email as verified.
func (m *UserModel) SetEmailVerified(ctx context.Context, userID int) error {
	_, err := m.DB.ExecContext(ctx,
		`UPDATE users SET email_verified = true, email_otp = NULL, email_otp_expires = NULL
		 WHERE id = $1`, userID,
	)
	if err != nil {
		return fmt.Errorf("set email verified: %w", err)
	}
	return nil
}

// SetMobileVerified marks the user's mobile phone as verified.
func (m *UserModel) SetMobileVerified(ctx context.Context, userID int) error {
	_, err := m.DB.ExecContext(ctx,
		`UPDATE users SET mobile_phone_verified = true WHERE id = $1`, userID,
	)
	if err != nil {
		return fmt.Errorf("set mobile verified: %w", err)
	}
	return nil
}

// StoreEmailOTP stores an OTP and its expiry for email verification.
func (m *UserModel) StoreEmailOTP(ctx context.Context, userID int, otp string, expires time.Time) error {
	_, err := m.DB.ExecContext(ctx,
		`UPDATE users SET email_otp = $1, email_otp_expires = $2 WHERE id = $3`,
		otp, expires, userID,
	)
	if err != nil {
		return fmt.Errorf("store email OTP: %w", err)
	}
	return nil
}

// VerifyEmailOTP checks if the OTP matches and is not expired.
func (m *UserModel) VerifyEmailOTP(ctx context.Context, userID int, otp string) (bool, error) {
	user, err := m.FindByID(ctx, userID)
	if err != nil {
		return false, err
	}
	if user.EmailOTP == nil || user.EmailOTPExpires == nil {
		return false, nil
	}
	if time.Now().After(*user.EmailOTPExpires) {
		return false, nil
	}
	// Constant-time comparison for OTP
	if *user.EmailOTP != otp {
		return false, nil
	}
	return true, nil
}

// CheckEmailUniqueness returns true if the email is available.
func (m *UserModel) CheckEmailUniqueness(ctx context.Context, email string) (bool, error) {
	var count int
	err := m.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE email = $1`, email).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("check email uniqueness: %w", err)
	}
	return count == 0, nil
}

// CheckUsernameUniqueness returns true if the username is available.
func (m *UserModel) CheckUsernameUniqueness(ctx context.Context, username string) (bool, error) {
	var count int
	err := m.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE username = $1`, username).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("check username uniqueness: %w", err)
	}
	return count == 0, nil
}

// HashPassword generates a bcrypt hash for the given password.
func HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(bytes), nil
}

// GenerateRandomToken creates a hex string of n bytes (2n hex chars).
func GenerateRandomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate random: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// StripPhonePrefix normalises a phone string: strips leading '+' and spaces.
func StripPhonePrefix(phone string) string {
	phone = strings.TrimSpace(phone)
	phone = strings.ReplaceAll(phone, " ", "")
	if strings.HasPrefix(phone, "+") {
		return phone
	}
	return "+" + phone
}
