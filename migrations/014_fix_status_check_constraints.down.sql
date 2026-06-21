ALTER TABLE listings DROP CONSTRAINT IF EXISTS listings_status_check;
ALTER TABLE listings ADD CONSTRAINT listings_status_check
    CHECK (status IN ('pending', 'active', 'rejected', 'sold', 'rented', 'expired', 'archived', 'draft'));

ALTER TABLE media_manager DROP CONSTRAINT IF EXISTS media_manager_status_check;
ALTER TABLE media_manager ADD CONSTRAINT media_manager_status_check
    CHECK (status IN ('pending','active','rejected','archived'));
