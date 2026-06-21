-- Migration 011: Consolidate agency credits into a single pool per agency.
--
-- Problem: credits table has UNIQUE (user_id, agency_id) — one row per
-- (member, agency) pair. This means only the member who received the grant
-- has spendable credits in UseCredits (which queries user_id = acting_member).
-- GetBalance uses OR (user_id OR agency_id), summing across all members,
-- creating a false "display balance" that doesn't match what UseCredits allows.
--
-- Fix: consolidate to exactly one row per agency (keyed by agency_id alone),
-- with partial unique indexes for both agency pools and personal wallets.

-- Step 1: Consolidate multi-row agencies into a single row.
-- Sum all credits per agency into the lowest-id row, then delete duplicates.
DO $$
DECLARE
    agg RECORD;
    keep_id INTEGER;
BEGIN
    FOR agg IN (
        SELECT agency_id, SUM(credits) AS total_credits
        FROM credits
        WHERE agency_id IS NOT NULL
        GROUP BY agency_id
        HAVING COUNT(*) > 1
    ) LOOP
        -- Find the row to keep (lowest id)
        SELECT id INTO keep_id FROM credits
        WHERE agency_id = agg.agency_id
        ORDER BY id ASC LIMIT 1;

        -- Set the kept row to the summed total
        UPDATE credits SET credits = agg.total_credits WHERE id = keep_id;

        -- Delete all other rows for this agency
        DELETE FROM credits WHERE agency_id = agg.agency_id AND id != keep_id;
    END LOOP;
END $$;

-- Step 2: Drop the old UNIQUE constraint on (user_id, agency_id)
-- The constraint name follows PostgreSQL's auto-naming convention.
ALTER TABLE credits DROP CONSTRAINT IF EXISTS credits_user_id_agency_id_key;

-- Step 3: Add partial unique index enforcing exactly one row per agency
CREATE UNIQUE INDEX IF NOT EXISTS idx_credits_agency_pool ON credits (agency_id) WHERE agency_id IS NOT NULL;

-- Step 4: Add partial unique index for personal wallets
-- (one row per user, with agency_id IS NULL)
CREATE UNIQUE INDEX IF NOT EXISTS idx_credits_personal_wallet ON credits (user_id) WHERE agency_id IS NULL;
