-- 001_initial_schema.down.sql
-- PronaAL PostgreSQL Migration — Drop everything created in 001_initial_schema.up.sql

BEGIN;

-- ============================================================
-- Drop triggers (must be dropped before functions)
-- ============================================================
DROP TRIGGER IF EXISTS set_sys_id_audit_log ON audit_log;
DROP TRIGGER IF EXISTS set_sys_id_saved_searches ON saved_searches;
DROP TRIGGER IF EXISTS set_sys_id_notifications ON notifications;
DROP TRIGGER IF EXISTS set_sys_id_payments ON payments;
DROP TRIGGER IF EXISTS set_sys_id_credits ON credits;
DROP TRIGGER IF EXISTS set_sys_id_groups ON "groups";
DROP TRIGGER IF EXISTS set_sys_id_agencies ON agencies;
DROP TRIGGER IF EXISTS set_sys_id_listings ON listings;
DROP TRIGGER IF EXISTS set_sys_id_users ON users;

DROP TRIGGER IF EXISTS set_updated_at_email_templates ON email_templates;
DROP TRIGGER IF EXISTS set_updated_at_payments ON payments;
DROP TRIGGER IF EXISTS set_updated_at_user_roles ON user_roles;
DROP TRIGGER IF EXISTS set_updated_at_credits ON credits;
DROP TRIGGER IF EXISTS set_updated_at_groups ON "groups";
DROP TRIGGER IF EXISTS set_updated_at_agencies ON agencies;
DROP TRIGGER IF EXISTS set_updated_at_listings ON listings;
DROP TRIGGER IF EXISTS set_updated_at_users ON users;

-- ============================================================
-- Drop functions
-- ============================================================
DROP FUNCTION IF EXISTS trigger_set_updated_at();
DROP FUNCTION IF EXISTS trigger_set_sys_id();
DROP FUNCTION IF EXISTS listings_search_vector();
DROP FUNCTION IF EXISTS generate_sys_id();

-- ============================================================
-- Drop tables (respect foreign key dependencies — reverse order)
-- ============================================================
DROP TABLE IF EXISTS audit_log CASCADE;
DROP TABLE IF EXISTS favorites CASCADE;
DROP TABLE IF EXISTS saved_searches CASCADE;
DROP TABLE IF EXISTS listing_views CASCADE;
DROP TABLE IF EXISTS notifications CASCADE;
DROP TABLE IF EXISTS stripe_session_processed CASCADE;
DROP TABLE IF EXISTS sys_properties CASCADE;
DROP TABLE IF EXISTS email_templates CASCADE;
DROP TABLE IF EXISTS payments CASCADE;
DROP TABLE IF EXISTS credits_history CASCADE;
DROP TABLE IF EXISTS credits CASCADE;
DROP TABLE IF EXISTS features CASCADE;
DROP TABLE IF EXISTS media_manager CASCADE;
DROP TABLE IF EXISTS user_roles CASCADE;
DROP TABLE IF EXISTS group_roles CASCADE;
DROP TABLE IF EXISTS group_members CASCADE;
DROP TABLE IF EXISTS "groups" CASCADE;
DROP TABLE IF EXISTS agencies CASCADE;
DROP TABLE IF EXISTS listings CASCADE;
DROP TABLE IF EXISTS roles CASCADE;
DROP TABLE IF EXISTS users CASCADE;

-- ============================================================
-- Drop extensions
-- ============================================================
DROP EXTENSION IF EXISTS "uuid-ossp";

-- Note: We intentionally do not drop the "uuid-ossp" extension
-- if it was pre-existing in the database, but DROP IF EXISTS
-- handles this gracefully.

COMMIT;
