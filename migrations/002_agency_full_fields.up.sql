-- 002_agency_full_fields.up.sql
-- PronaAL PostgreSQL Migration — Add missing agency fields for full create agency feature

BEGIN;

ALTER TABLE agencies ADD COLUMN IF NOT EXISTS year_created SMALLINT DEFAULT NULL;
ALTER TABLE agencies ADD COLUMN IF NOT EXISTS youtube VARCHAR(500) DEFAULT NULL;
ALTER TABLE agencies ADD COLUMN IF NOT EXISTS tiktok VARCHAR(500) DEFAULT NULL;
ALTER TABLE agencies ADD COLUMN IF NOT EXISTS whatsapp VARCHAR(500) DEFAULT NULL;

COMMIT;
