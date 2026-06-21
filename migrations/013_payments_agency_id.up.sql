-- Migration 013: Add agency_id to stripe_session_processed
-- to support purchasing credits that land in the agency pool.
-- (payments table already has credits_for_agency_id.)

ALTER TABLE stripe_session_processed ADD COLUMN IF NOT EXISTS agency_id INT NULL REFERENCES agencies(id) ON DELETE SET NULL;
