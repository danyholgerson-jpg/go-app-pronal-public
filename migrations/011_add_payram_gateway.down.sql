-- Migration: 011_add_payram_gateway.down.sql

BEGIN;
DROP INDEX IF EXISTS idx_payments_payram_reference_id;
ALTER TABLE payments DROP COLUMN IF EXISTS payram_reference_id;
COMMIT;
