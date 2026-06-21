-- Migration 014: Fix status CHECK constraints on listings and media_manager
-- to include all values the application actually writes.
--
-- Application writes these statuses that were NOT in the original CHECK:
--   listings.status: 'accepted', 'non_accepted', 'deleted', 'to_be_deleted'
--   media_manager.status: 'to_be_deleted'

ALTER TABLE listings DROP CONSTRAINT IF EXISTS listings_status_check;
ALTER TABLE listings ADD CONSTRAINT listings_status_check
    CHECK (status IN ('pending','active','accepted','non_accepted','rejected','sold','rented','expired','archived','draft','deleted','to_be_deleted'));

ALTER TABLE media_manager DROP CONSTRAINT IF EXISTS media_manager_status_check;
ALTER TABLE media_manager ADD CONSTRAINT media_manager_status_check
    CHECK (status IN ('pending','active','rejected','archived','to_be_deleted'));
