-- Create contact_inquiries table for storing property contact form submissions.
-- This table exists on colleague 1 but was never committed as a migration.
-- Run on IONOS: psql -h localhost -U pronal -d pronal -f migrations/005_contact_inquiries.up.sql

CREATE TABLE IF NOT EXISTS contact_inquiries (
    id          SERIAL PRIMARY KEY,
    listing_id  INTEGER NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
    user_id     INTEGER REFERENCES users(id) ON DELETE SET NULL,
    name        VARCHAR(255) NOT NULL DEFAULT '',
    email       VARCHAR(255) NOT NULL DEFAULT '',
    phone       VARCHAR(50) NOT NULL DEFAULT '',
    message     TEXT NOT NULL DEFAULT '',
    ip_address  VARCHAR(45) NOT NULL DEFAULT '',
    created_at  TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_contact_inquiries_listing_id ON contact_inquiries(listing_id);
CREATE INDEX IF NOT EXISTS idx_contact_inquiries_user_id ON contact_inquiries(user_id);

GRANT ALL ON contact_inquiries TO pronal;
GRANT USAGE, SELECT ON SEQUENCE contact_inquiries_id_seq TO pronal;
