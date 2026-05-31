-- 001_initial_schema.up.sql
-- PronaAL PostgreSQL Migration — Initial Schema
-- Converts MySQL 8.0 schema to PostgreSQL 16+ with idiomatic types.

BEGIN;

-- ============================================================
-- Extensions
-- ============================================================
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

-- ============================================================
-- Helper function: generate a compact, URL-safe sys_id
-- Format: 16-char hex string derived from UUID v4
-- ============================================================
CREATE OR REPLACE FUNCTION generate_sys_id()
RETURNS VARCHAR(32)
LANGUAGE plpgsql
VOLATILE
AS $$
DECLARE
  raw_uuid UUID;
BEGIN
  raw_uuid := uuid_generate_v4();
  -- Take the hex of the UUID, strip hyphens → 32-char hex string
  RETURN replace(raw_uuid::text, '-', '');
END;
$$;

-- ============================================================
-- Table 1: users
-- ============================================================
CREATE TABLE users (
    id                      SERIAL PRIMARY KEY,
    sys_id                  VARCHAR(32) NOT NULL DEFAULT generate_sys_id(),
    first_name              VARCHAR(255) NOT NULL DEFAULT '',
    last_name               VARCHAR(255) NOT NULL DEFAULT '',
    email                   VARCHAR(255) NOT NULL,
    mobile_phone            VARCHAR(50) NOT NULL DEFAULT '',
    username                VARCHAR(255) NOT NULL,
    password_hash           VARCHAR(255) NOT NULL DEFAULT '',
    user_type               VARCHAR(20) NOT NULL DEFAULT 'private'
                            CHECK (user_type IN ('private', 'agent', 'agency', 'admin', 'super_admin')),
    active                  BOOLEAN NOT NULL DEFAULT true,
    avatar_link             VARCHAR(500) DEFAULT NULL,
    bio                     TEXT DEFAULT NULL,
    email_verified          BOOLEAN NOT NULL DEFAULT false,
    mobile_phone_verified   BOOLEAN NOT NULL DEFAULT false,
    email_otp               VARCHAR(10) DEFAULT NULL,
    email_otp_expires       TIMESTAMP DEFAULT NULL,
    email_verify_token      VARCHAR(255) DEFAULT NULL,
    email_verify_expires    TIMESTAMP DEFAULT NULL,
    lang                    VARCHAR(10) NOT NULL DEFAULT 'sq',
    stripe_customer_id      VARCHAR(255) DEFAULT NULL,
    created_at              TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_users_email ON users (email);
CREATE UNIQUE INDEX idx_users_username ON users (username);
CREATE INDEX idx_users_user_type ON users (user_type);
CREATE INDEX idx_users_active ON users (active);
CREATE INDEX idx_users_stripe_customer ON users (stripe_customer_id);

-- ============================================================
-- Table 2: listings
-- ============================================================
CREATE TABLE listings (
    id                        SERIAL PRIMARY KEY,
    sys_id                    VARCHAR(32) NOT NULL DEFAULT generate_sys_id(),
    title                     VARCHAR(500) NOT NULL DEFAULT '',
    title_english             VARCHAR(500) DEFAULT NULL,
    title_italian             VARCHAR(500) DEFAULT NULL,
    type                      VARCHAR(100) NOT NULL DEFAULT '',
    offer_type                VARCHAR(10) NOT NULL DEFAULT 'sale'
                               CHECK (offer_type IN ('sale', 'rent', 'auction')),
    price                     DECIMAL(12, 2) NOT NULL DEFAULT 0.00,
    currency                  VARCHAR(10) NOT NULL DEFAULT 'EUR',
    rooms                     SMALLINT NOT NULL DEFAULT 0,
    bathrooms                 SMALLINT NOT NULL DEFAULT 0,
    area                      INT NOT NULL DEFAULT 0,
    year_built                SMALLINT DEFAULT NULL,
    kati                      INT DEFAULT NULL,
    address                   VARCHAR(500) NOT NULL DEFAULT '',
    city                      VARCHAR(255) NOT NULL DEFAULT '',
    county                    VARCHAR(255) NOT NULL DEFAULT '',
    lat                       DECIMAL(10, 7) DEFAULT NULL,
    lng                       DECIMAL(10, 7) DEFAULT NULL,
    image                     VARCHAR(500) DEFAULT NULL,
    images                    TEXT DEFAULT NULL,
    description               TEXT DEFAULT NULL,
    description_english       TEXT DEFAULT NULL,
    description_italian       TEXT DEFAULT NULL,
    feature_ids               TEXT DEFAULT NULL,
    is_featured               BOOLEAN NOT NULL DEFAULT false,
    is_new                    BOOLEAN NOT NULL DEFAULT false,
    pending_credits           INT NOT NULL DEFAULT 0,
    listed_by                 VARCHAR(255) DEFAULT NULL,
    agent                     JSONB DEFAULT NULL,
    responsable               VARCHAR(255) DEFAULT NULL,
    responsable_id            INT DEFAULT NULL REFERENCES users(id) ON DELETE SET NULL,
    status                    VARCHAR(20) NOT NULL DEFAULT 'pending'
                               CHECK (status IN ('pending', 'active', 'rejected', 'sold', 'rented', 'expired', 'archived', 'draft')),
    active                    BOOLEAN NOT NULL DEFAULT true,
    valid_from                DATE DEFAULT NULL,
    valid_until               DATE DEFAULT NULL,
    subscription_valid_until  DATE DEFAULT NULL,
    reason_not_accepted       VARCHAR(512) DEFAULT NULL,
    audit_images              BOOLEAN NOT NULL DEFAULT false,
    show_mobile               BOOLEAN NOT NULL DEFAULT true,
    post_views                INT NOT NULL DEFAULT 0,
    created_at                TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at                TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_listings_status ON listings (status);
CREATE INDEX idx_listings_active ON listings (active);
CREATE INDEX idx_listings_offer_type ON listings (offer_type);
CREATE INDEX idx_listings_price ON listings (price);
CREATE INDEX idx_listings_city ON listings (city);
CREATE INDEX idx_listings_type ON listings (type);
CREATE INDEX idx_listings_responsable_id ON listings (responsable_id);
CREATE INDEX idx_listings_created_at ON listings (created_at DESC);
CREATE INDEX idx_listings_is_featured ON listings (is_featured) WHERE is_featured = true;
CREATE INDEX idx_listings_lat_lng ON listings (lat, lng);
CREATE INDEX idx_listings_valid_until ON listings (valid_until);
CREATE INDEX idx_listings_subscription_valid ON listings (subscription_valid_until);

-- ============================================================
-- Table 3: agencies
-- ============================================================
CREATE TABLE agencies (
    id                         SERIAL PRIMARY KEY,
    sys_id                     VARCHAR(32) NOT NULL DEFAULT generate_sys_id(),
    name                       VARCHAR(255) NOT NULL DEFAULT '',
    description_en             TEXT DEFAULT NULL,
    description_al             TEXT DEFAULT NULL,
    description_it             TEXT DEFAULT NULL,
    agency_profile_image_id    VARCHAR(255) DEFAULT NULL,
    address                    VARCHAR(500) NOT NULL DEFAULT '',
    city                       VARCHAR(255) NOT NULL DEFAULT '',
    county                     VARCHAR(255) NOT NULL DEFAULT '',
    lat                        DECIMAL(10, 7) DEFAULT NULL,
    lng                        DECIMAL(10, 7) DEFAULT NULL,
    phone                      VARCHAR(50) DEFAULT NULL,
    website                    VARCHAR(500) DEFAULT NULL,
    email                      VARCHAR(255) NOT NULL DEFAULT '',
    email_verified             BOOLEAN NOT NULL DEFAULT false,
    agency_manager_id          INT DEFAULT NULL REFERENCES users(id) ON DELETE SET NULL,
    subscription_valid_until   DATE DEFAULT NULL,
    is_active                  BOOLEAN NOT NULL DEFAULT true,
    facebook                   VARCHAR(500) DEFAULT NULL,
    instagram                  VARCHAR(500) DEFAULT NULL,
    twitter                    VARCHAR(500) DEFAULT NULL,
    linkedin                   VARCHAR(500) DEFAULT NULL,
    created_at                 TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at                 TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_agencies_city ON agencies (city);
CREATE INDEX idx_agencies_is_active ON agencies (is_active);
CREATE INDEX idx_agencies_manager ON agencies (agency_manager_id);

-- ============================================================
-- Table 4: groups
-- ============================================================
CREATE TABLE "groups" (
    id                             SERIAL PRIMARY KEY,
    sys_id                         VARCHAR(32) NOT NULL DEFAULT generate_sys_id(),
    name                           VARCHAR(255) NOT NULL DEFAULT '',
    description                    TEXT DEFAULT NULL,
    group_manager                  VARCHAR(255) DEFAULT NULL,
    group_manager_id               INT DEFAULT NULL REFERENCES users(id) ON DELETE SET NULL,
    is_agency                      BOOLEAN NOT NULL DEFAULT false,
    agency_id                      INT DEFAULT NULL REFERENCES agencies(id) ON DELETE SET NULL,
    can_manage_group_listings      BOOLEAN NOT NULL DEFAULT false,
    can_manage_agency_credits      BOOLEAN NOT NULL DEFAULT false,
    can_list_agency_posts          BOOLEAN NOT NULL DEFAULT false,
    group_managers                 TEXT DEFAULT NULL,
    status                         VARCHAR(20) NOT NULL DEFAULT 'active'
                                    CHECK (status IN ('active', 'inactive', 'suspended')),
    active                         BOOLEAN NOT NULL DEFAULT true,
    created_at                     TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at                     TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_groups_agency_id ON "groups" (agency_id);
CREATE INDEX idx_groups_manager ON "groups" (group_manager_id);
CREATE INDEX idx_groups_status ON "groups" (status);

-- ============================================================
-- Table 5: group_members
-- ============================================================
CREATE TABLE group_members (
    group_id       INT NOT NULL REFERENCES "groups"(id) ON DELETE CASCADE,
    sys_id         VARCHAR(32) NOT NULL DEFAULT generate_sys_id(),
    user_id        INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    group_name     VARCHAR(255) DEFAULT NULL,
    user_name      VARCHAR(255) DEFAULT NULL,
    status         VARCHAR(20) NOT NULL DEFAULT 'active'
                    CHECK (status IN ('active', 'inactive', 'removed', 'pending')),
    PRIMARY KEY (group_id, user_id)
);

CREATE INDEX idx_group_members_user ON group_members (user_id);
CREATE INDEX idx_group_members_status ON group_members (status);

-- ============================================================
-- Table 6: group_roles
-- ============================================================
CREATE TABLE roles (
    id          SERIAL PRIMARY KEY,
    name        VARCHAR(100) NOT NULL,
    description TEXT DEFAULT NULL,
    created_at  TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_roles_name ON roles (name);

-- ============================================================
-- Table 8: user_roles
-- ============================================================
CREATE TABLE group_roles (
    id             SERIAL PRIMARY KEY,
    sys_id         VARCHAR(32) NOT NULL DEFAULT generate_sys_id(),
    group_id       INT NOT NULL REFERENCES "groups"(id) ON DELETE CASCADE,
    role_id        INT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    inherited_from VARCHAR(255) DEFAULT NULL,
    created_at     TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_group_roles_group ON group_roles (group_id);
CREATE INDEX idx_group_roles_role ON group_roles (role_id);

-- ============================================================
-- Table 7: roles
-- ============================================================
CREATE TABLE user_roles (
    id           SERIAL PRIMARY KEY,
    user_id      INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role_id      INT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    group_id     INT DEFAULT NULL REFERENCES "groups"(id) ON DELETE CASCADE,
    inherited    BOOLEAN NOT NULL DEFAULT false,
    sys_id       VARCHAR(32) NOT NULL DEFAULT generate_sys_id(),
    created_at   TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMP NOT NULL DEFAULT NOW(),
    changed_by   VARCHAR(255) DEFAULT NULL
);

CREATE INDEX idx_user_roles_user ON user_roles (user_id);
CREATE INDEX idx_user_roles_role ON user_roles (role_id);
CREATE INDEX idx_user_roles_group ON user_roles (group_id);

-- ============================================================
-- Table 9: media_manager
-- ============================================================
CREATE TABLE media_manager (
    id             SERIAL PRIMARY KEY,
    sys_id         VARCHAR(32) NOT NULL DEFAULT generate_sys_id(),
    media_url      VARCHAR(500) NOT NULL DEFAULT '',
    listing_id     INT DEFAULT NULL REFERENCES listings(id) ON DELETE CASCADE,
    user_id        INT DEFAULT NULL REFERENCES users(id) ON DELETE CASCADE,
    agency_id      INT DEFAULT NULL REFERENCES agencies(id) ON DELETE CASCADE,
    avatar         BOOLEAN NOT NULL DEFAULT false,
    status         VARCHAR(20) NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending', 'active', 'rejected', 'archived')),
    to_audit       BOOLEAN NOT NULL DEFAULT false,
    audit_status   VARCHAR(20) DEFAULT NULL
                    CHECK (audit_status IN ('pending', 'approved', 'rejected')),
    reason_failed  TEXT DEFAULT NULL,
    created_at     TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_media_manager_listing ON media_manager (listing_id);
CREATE INDEX idx_media_manager_user ON media_manager (user_id);
CREATE INDEX idx_media_manager_agency ON media_manager (agency_id);
CREATE INDEX idx_media_manager_status ON media_manager (status);
CREATE INDEX idx_media_manager_audit ON media_manager (audit_status) WHERE audit_status IS NOT NULL;

-- ============================================================
-- Table 10: features
-- ============================================================
CREATE TABLE features (
    id          SERIAL PRIMARY KEY,
    name        VARCHAR(255) NOT NULL DEFAULT '',
    name_en     VARCHAR(255) DEFAULT NULL,
    name_it     VARCHAR(255) DEFAULT NULL,
    icon        VARCHAR(255) DEFAULT NULL,
    created_at  TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_features_name ON features (name);

-- ============================================================
-- Table 11: credits
-- ============================================================
CREATE TABLE credits (
    id          SERIAL PRIMARY KEY,
    sys_id      VARCHAR(32) NOT NULL DEFAULT generate_sys_id(),
    credits     INT NOT NULL DEFAULT 0,
    user_id     INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    agency_id   INT DEFAULT NULL REFERENCES agencies(id) ON DELETE CASCADE,
    created_at  TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMP NOT NULL DEFAULT NOW(),
    -- One credit record per user per agency
    UNIQUE (user_id, agency_id)
);

CREATE INDEX idx_credits_user ON credits (user_id);
CREATE INDEX idx_credits_agency ON credits (agency_id);

-- ============================================================
-- Table 12: credits_history
-- ============================================================
CREATE TABLE credits_history (
    id           SERIAL PRIMARY KEY,
    user_id      INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    agency_id    INT DEFAULT NULL REFERENCES agencies(id) ON DELETE SET NULL,
    amount       INT NOT NULL DEFAULT 0,
    type         VARCHAR(32) NOT NULL
                  CHECK (type IN ('purchase', 'usage', 'refund', 'bonus', 'adjustment', 'expired', 'transfer')),
    reference_id INT DEFAULT NULL,
    description  TEXT DEFAULT NULL,
    created_at   TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_credits_history_user ON credits_history (user_id);
CREATE INDEX idx_credits_history_agency ON credits_history (agency_id);
CREATE INDEX idx_credits_history_type ON credits_history (type);
CREATE INDEX idx_credits_history_created ON credits_history (created_at DESC);

-- ============================================================
-- Table 13: payments
-- ============================================================
CREATE TABLE payments (
    id                       SERIAL PRIMARY KEY,
    sys_id                   VARCHAR(32) NOT NULL DEFAULT generate_sys_id(),
    user_id                  INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    stripe_session_id        VARCHAR(255) DEFAULT NULL,
    stripe_payment_intent_id VARCHAR(255) DEFAULT NULL,
    amount                   DECIMAL(12, 2) NOT NULL DEFAULT 0.00,
    currency                 VARCHAR(10) NOT NULL DEFAULT 'EUR',
    status                   VARCHAR(50) NOT NULL DEFAULT 'pending',
    credits_purchased        INT NOT NULL DEFAULT 0,
    credits_for_user_id      INT DEFAULT NULL REFERENCES users(id) ON DELETE SET NULL,
    credits_for_agency_id    INT DEFAULT NULL REFERENCES agencies(id) ON DELETE SET NULL,
    success_redirect_url     VARCHAR(500) DEFAULT NULL,
    created_at               TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at               TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_payments_user ON payments (user_id);
CREATE INDEX idx_payments_status ON payments (status);
CREATE INDEX idx_payments_stripe_session ON payments (stripe_session_id);
CREATE INDEX idx_payments_stripe_intent ON payments (stripe_payment_intent_id);
CREATE INDEX idx_payments_created ON payments (created_at DESC);

-- ============================================================
-- Table 14: email_templates
-- ============================================================
CREATE TABLE email_templates (
    id           SERIAL PRIMARY KEY,
    slug         VARCHAR(100) NOT NULL,
    subject      VARCHAR(500) NOT NULL DEFAULT '',
    body_plain   TEXT DEFAULT NULL,
    body_html    TEXT DEFAULT NULL,
    created_at   TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMP NOT NULL DEFAULT NOW(),
    lang         VARCHAR(10) NOT NULL DEFAULT 'sq'
);

CREATE UNIQUE INDEX idx_email_templates_slug_lang ON email_templates (slug, lang);

-- ============================================================
-- Table 15: sys_properties
-- ============================================================
CREATE TABLE sys_properties (
    id              SERIAL PRIMARY KEY,
    property_name   VARCHAR(255) NOT NULL,
    property_value  TEXT DEFAULT NULL
);

CREATE UNIQUE INDEX idx_sys_properties_name ON sys_properties (property_name);

-- ============================================================
-- Table 16: stripe_session_processed
-- ============================================================
CREATE TABLE stripe_session_processed (
    id          SERIAL PRIMARY KEY,
    session_id  VARCHAR(255) NOT NULL
);

CREATE UNIQUE INDEX idx_stripe_session ON stripe_session_processed (session_id);

-- ============================================================
-- Table 17: notifications
-- ============================================================
CREATE TABLE notifications (
    id              SERIAL PRIMARY KEY,
    sys_id          VARCHAR(32) NOT NULL DEFAULT generate_sys_id(),
    user_id         INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title           VARCHAR(500) NOT NULL DEFAULT '',
    body            TEXT DEFAULT NULL,
    type            VARCHAR(50) NOT NULL DEFAULT 'info'
                    CHECK (type IN ('info', 'success', 'warning', 'error', 'listing', 'payment', 'credit')),
    reference_type  VARCHAR(50) DEFAULT NULL,
    reference_id    INT DEFAULT NULL,
    is_read         BOOLEAN NOT NULL DEFAULT false,
    created_at      TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_notifications_user ON notifications (user_id);
CREATE INDEX idx_notifications_is_read ON notifications (is_read);
CREATE INDEX idx_notifications_type ON notifications (type);
CREATE INDEX idx_notifications_created ON notifications (created_at DESC);

-- ============================================================
-- Table 18: listing_views
-- ============================================================
CREATE TABLE listing_views (
    id           SERIAL PRIMARY KEY,
    listing_id   INT NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
    user_id      INT DEFAULT NULL REFERENCES users(id) ON DELETE SET NULL,
    ip_address   VARCHAR(45) DEFAULT NULL,
    user_agent   TEXT DEFAULT NULL,
    viewed_at    TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_listing_views_listing ON listing_views (listing_id);
CREATE INDEX idx_listing_views_viewed ON listing_views (viewed_at DESC);

-- ============================================================
-- Table 19: saved_searches
-- ============================================================
CREATE TABLE saved_searches (
    id          SERIAL PRIMARY KEY,
    sys_id      VARCHAR(32) NOT NULL DEFAULT generate_sys_id(),
    user_id     INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name        VARCHAR(255) NOT NULL DEFAULT '',
    filters     JSONB NOT NULL DEFAULT '{}',
    notify      BOOLEAN NOT NULL DEFAULT false,
    created_at  TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_saved_searches_user ON saved_searches (user_id);

-- ============================================================
-- Table 20: favorites
-- ============================================================
CREATE TABLE favorites (
    id          SERIAL PRIMARY KEY,
    user_id     INT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    listing_id  INT NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
    created_at  TIMESTAMP NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, listing_id)
);

CREATE INDEX idx_favorites_user ON favorites (user_id);
CREATE INDEX idx_favorites_listing ON favorites (listing_id);

-- ============================================================
-- Table 21: audit_log
-- ============================================================
CREATE TABLE audit_log (
    id          SERIAL PRIMARY KEY,
    sys_id      VARCHAR(32) NOT NULL DEFAULT generate_sys_id(),
    user_id     INT DEFAULT NULL REFERENCES users(id) ON DELETE SET NULL,
    action      VARCHAR(100) NOT NULL,
    entity_type VARCHAR(100) NOT NULL,
    entity_id   INT DEFAULT NULL,
    old_values  JSONB DEFAULT NULL,
    new_values  JSONB DEFAULT NULL,
    ip_address  VARCHAR(45) DEFAULT NULL,
    user_agent  TEXT DEFAULT NULL,
    created_at  TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_audit_log_user ON audit_log (user_id);
CREATE INDEX idx_audit_log_action ON audit_log (action);
CREATE INDEX idx_audit_log_entity ON audit_log (entity_type, entity_id);
CREATE INDEX idx_audit_log_created ON audit_log (created_at DESC);

-- ============================================================
-- Updated-at trigger function
-- ============================================================
CREATE OR REPLACE FUNCTION trigger_set_updated_at()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$;

-- Apply to tables with updated_at
CREATE TRIGGER set_updated_at_users
    BEFORE UPDATE ON users
    FOR EACH ROW
    EXECUTE FUNCTION trigger_set_updated_at();

COMMIT;
COMMIT;
