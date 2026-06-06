package models

import (
	"database/sql"
	"fmt"
	"time"

	_ "github.com/lib/pq"
)

// DB is the global database connection pool.
var DB *sql.DB

// InitDB opens a connection to PostgreSQL, pings it, and configures pool settings.
func InitDB(databaseURL string) error {
	var err error
	DB, err = sql.Open("postgres", databaseURL)
	if err != nil {
		return fmt.Errorf("db: open: %w", err)
	}

	// Pool settings (tuned for PgBouncer transaction pooling)
	DB.SetMaxOpenConns(150)
	DB.SetMaxIdleConns(50)
	DB.SetConnMaxLifetime(5 * time.Minute)
	DB.SetConnMaxIdleTime(2 * time.Minute)

	if err = DB.Ping(); err != nil {
		return fmt.Errorf("db: ping: %w", err)
	}

	return nil
}

// GetDB returns the global database connection.
func GetDB() *sql.DB {
	return DB
}

// CloseDB closes the global database connection.
func CloseDB() error {
	if DB != nil {
		return DB.Close()
	}
	return nil
}
