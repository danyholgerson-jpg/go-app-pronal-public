-- Rollback migration 011: Restore UNIQUE (user_id, agency_id) and remove
-- the partial unique indexes.
DROP INDEX IF EXISTS idx_credits_agency_pool;
DROP INDEX IF EXISTS idx_credits_personal_wallet;
ALTER TABLE credits ADD CONSTRAINT credits_user_id_agency_id_key UNIQUE (user_id, agency_id);
