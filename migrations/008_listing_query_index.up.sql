-- Add composite index for listing search queries
-- (active, status) filters active listings, created_at DESC sorts newest first
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_listings_active_status_created
ON listings (active, status, created_at DESC);
