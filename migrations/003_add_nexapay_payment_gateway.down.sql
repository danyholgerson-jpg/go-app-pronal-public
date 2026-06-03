-- Migration: 003_add_nexapay_payment_gateway.down.sql
-- Rollback: removes NexaPay columns

BEGIN;

DROP INDEX IF EXISTS idx_payments_nexapay_payment_id;
DROP INDEX IF EXISTS idx_payments_gateway;

ALTER TABLE payments DROP COLUMN IF EXISTS raw_webhook;
ALTER TABLE payments DROP COLUMN IF EXISTS nexapay_payment_id;
ALTER TABLE payments DROP COLUMN IF EXISTS gateway;

COMMIT;
