-- Migration: 011_add_payram_gateway.up.sql
-- Adds payram_reference_id column to payments table.
-- The existing gateway column (from migration 003) already supports multiple gateways.

BEGIN;

-- PayRam's reference ID (UUID) for webhook lookup
ALTER TABLE payments
    ADD COLUMN IF NOT EXISTS payram_reference_id VARCHAR(255) NULL;

-- Index for O(1) webhook lookups
CREATE UNIQUE INDEX IF NOT EXISTS idx_payments_payram_reference_id
    ON payments (payram_reference_id)
    WHERE payram_reference_id IS NOT NULL;

COMMIT;
