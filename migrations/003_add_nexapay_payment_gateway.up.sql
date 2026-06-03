-- Migration: 003_add_nexapay_payment_gateway.up.sql
-- Adds NexaPay support columns to the payments table.

BEGIN;

-- Add gateway column to distinguish stripe vs nexapay payments
ALTER TABLE payments
    ADD COLUMN IF NOT EXISTS gateway VARCHAR(20) NOT NULL DEFAULT 'stripe';

-- Add NexaPay-specific payment ID for fast webhook lookups
ALTER TABLE payments
    ADD COLUMN IF NOT EXISTS nexapay_payment_id VARCHAR(255) NULL;

-- Add raw webhook storage for audit purposes
ALTER TABLE payments
    ADD COLUMN IF NOT EXISTS raw_webhook JSONB NULL;

-- Add index on nexapay_payment_id for O(1) webhook lookups
CREATE UNIQUE INDEX IF NOT EXISTS idx_payments_nexapay_payment_id
    ON payments (nexapay_payment_id)
    WHERE nexapay_payment_id IS NOT NULL;

-- Add index on gateway for filtering by payment type
CREATE INDEX IF NOT EXISTS idx_payments_gateway
    ON payments (gateway);

-- Update existing records to mark them as stripe payments
UPDATE payments SET gateway = 'stripe' WHERE gateway = 'stripe' OR gateway IS NULL;

COMMIT;
